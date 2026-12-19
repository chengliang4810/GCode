package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	sessionstore "gcode/internal/session/store"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/filepreview"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

var (
	_ contracts.LinkedFileService          = (*Engine)(nil)
	_ contracts.WorkspaceLinkedFileService = (*Engine)(nil)
)

const linkedTextLimit = 16 << 20

var errLinkedFileCredential = errors.New("linked file is an application credential store")

// The temporary bytes are written without this lock. Only publishing a complete
// immutable resource is serialized, independently from the engine state lock.
var linkedResourcePublish sync.Mutex

func (e *Engine) ReadLinkedFile(ctx context.Context, request contracts.LinkedFileRequest) (contracts.LinkedFileResult, error) {
	return e.readLinkedFile(ctx, request, e.openLocalLinkedFile)
}

func (e *Engine) ReadWorkspaceLinkedFile(ctx context.Context, request contracts.LinkedFileRequest) (contracts.LinkedFileResult, error) {
	if request.SessionID == "" {
		return contracts.LinkedFileResult{}, errors.New("a source session is required")
	}
	return e.readLinkedFile(ctx, request, e.openWorkspaceLinkedFile)
}

func (e *Engine) readLinkedFile(ctx context.Context, request contracts.LinkedFileRequest, open func(string, string) (*os.File, string, int64, error)) (contracts.LinkedFileResult, error) {
	var result contracts.LinkedFileResult
	if request.Path == "" || len(request.Path) > 32<<10 || strings.ContainsRune(request.Path, 0) {
		return result, errors.New("invalid linked file path")
	}
	// Copy ownership metadata; filesystem reads and image validation happen
	// outside the core lock so opening a file does not stop model events.
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return result, err
	}
	var session contracts.Session
	if request.SessionID != "" {
		index := e.state.SessionIndex(request.SessionID)
		if index < 0 {
			e.mu.Unlock()
			return result, errors.New("source session not found")
		}
		if err := e.journal.EnsureLoaded(request.SessionID); err != nil {
			e.mu.Unlock()
			return result, err
		}
		session = e.state.Sessions[index]
	}
	var project contracts.Project
	for _, candidate := range e.state.Projects {
		if candidate.ID == session.ProjectID {
			project = candidate
			break
		}
	}
	files := slices.Clone(e.state.Files)
	rootID := e.storage.ActiveRootID()
	if request.SessionID != "" {
		rootID = session.StorageRootID
	}
	dataRoot, err := e.storage.Resolve(rootID)
	e.evictIdleSessionsLocked()
	e.mu.Unlock()
	if err != nil {
		return result, err
	}

	if err := ctx.Err(); err != nil {
		return result, err
	}
	handle, absolute, size, err := open(session.CWD, filepath.FromSlash(request.Path))
	if err != nil {
		return result, err
	}
	defer handle.Close()
	extension := strings.ToLower(filepath.Ext(absolute))
	imageFormat := linkedImageFormat(extension)
	source := request.Source && (extension == ".html" || extension == ".htm" || extension == ".xhtml")
	preview := filepreview.Builtin(absolute) && !source
	limit := int64(linkedTextLimit)
	if imageFormat != "" || preview || filepreview.External(absolute, nil) {
		limit = contracts.MaxAttachmentBytes
	}
	data, err := readBoundedWorkspaceFile(ctx, handle, size, limit)
	if errors.Is(err, errWorkspaceFileTooLarge) {
		return result, fmt.Errorf("linked file exceeds %d MiB", limit>>20)
	}
	if err != nil {
		return result, err
	}
	file := contracts.File{
		ID: linkedFileID(dataRoot, request.SessionID, absolute), Path: filepath.ToSlash(absolute),
		Name: filepath.Base(absolute), Kind: "file", Loaded: true, ReadOnly: true, Version: fileVersion(data),
	}
	// Ownership comes from the registered project and source session, not the
	// asynchronously populated file index. Other checkouts/CWDs remain read-only.
	if project.ID != "" && linkedWithin(session.CWD, absolute) && linkedWithin(project.Path, absolute) {
		projectRoot, _ := filepath.EvalSymlinks(project.Path)
		relative, relErr := filepath.Rel(projectRoot, absolute)
		if relErr != nil || !filepath.IsLocal(relative) {
			return result, errors.New("linked file is outside its project")
		}
		file.Path = filepath.ToSlash(relative)
		file.ID, file.ProjectID, file.ReadOnly = project.ID+":"+file.Path, project.ID, false
		if parent := filepath.ToSlash(filepath.Dir(relative)); parent != "." {
			file.ParentID = project.ID + ":" + parent
		}
		for _, candidate := range files {
			if candidate.ProjectID == project.ID && candidate.Kind != "directory" &&
				sameLinkedPath(filepath.Join(projectRoot, filepath.FromSlash(candidate.Path)), absolute) {
				file.ID, file.ProjectID, file.Path, file.ParentID = candidate.ID, candidate.ProjectID, candidate.Path, candidate.ParentID
				file.ReadOnly = candidate.ReadOnly
				break
			}
		}
	}
	if imageFormat == "" {
		if source && (!utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0) {
			return result, errors.New("linked source is not UTF-8 text")
		}
		if preview || filepreview.External(absolute, data) {
			file.Kind = contracts.FileExternal
			if preview {
				file.Kind = contracts.FilePreview
			}
			key, err := cacheLinkedFile(ctx, dataRoot, extension, data)
			if err != nil {
				return result, err
			}
			file.AssetRef = managedResourceRef(rootID, key)
			return contracts.LinkedFileResult{File: file, AbsolutePath: filepath.ToSlash(absolute)}, nil
		}
		file.Content = string(data)
	} else {
		if err := validateLinkedImage(ctx, data, imageFormat); err != nil {
			return result, err
		}
		file.Kind = "image"
		key, err := cacheLinkedFile(ctx, dataRoot, extension, data)
		if err != nil {
			return result, err
		}
		file.AssetRef = managedResourceRef(rootID, key)
	}
	e.mu.Lock()
	err = e.checkLocked(ctx)
	if err == nil && file.ProjectID != "" {
		sessionIndex := e.state.SessionIndex(request.SessionID)
		projectIndex := slices.IndexFunc(e.state.Projects, func(candidate contracts.Project) bool {
			return candidate.ID == project.ID && candidate.Path == project.Path
		})
		index := slices.IndexFunc(e.state.Files, func(candidate contracts.File) bool {
			return candidate.ID == file.ID && candidate.ProjectID == file.ProjectID && candidate.Path == file.Path
		})
		if projectIndex < 0 || sessionIndex < 0 || e.state.Sessions[sessionIndex].CWD != session.CWD ||
			e.state.Sessions[sessionIndex].ProjectID != session.ProjectID {
			err = errors.New("linked file project changed while reading")
		} else if index < 0 || e.state.Files[index] != file {
			if index < 0 {
				e.state.Files = append(e.state.Files, file)
			} else {
				e.state.Files[index] = file
			}
			// Publish the authoritative loaded buffer before returning it.
			// Later message deltas use this snapshot's Files projection, so
			// they cannot restore an older unloaded/empty file in the client.
			e.publishLocked(contracts.Event{Kind: contracts.EventFileRead, SessionID: request.SessionID})
		}
	}
	e.mu.Unlock()
	if err != nil {
		return result, err
	}
	return contracts.LinkedFileResult{File: file, AbsolutePath: filepath.ToSlash(absolute)}, nil
}

func cacheLinkedFile(ctx context.Context, directory, extension string, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	key := "linked-" + hex.EncodeToString(sum[:]) + extension
	root, err := managedUploadsRoot(directory)
	if err != nil {
		return "", err
	}
	defer root.Close()
	exists := func() (bool, error) {
		info, err := root.Lstat(key)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
			return false, errors.New("invalid cached linked file")
		}
		return true, nil
	}
	if present, err := exists(); present || err != nil {
		return key, err
	}
	tempName := contracts.NewID("linked-file")
	temp, err := root.OpenFile(tempName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer root.Remove(tempName)
	if _, err := io.Copy(temp, linkedContextReader{ctx: ctx, reader: bytes.NewReader(data)}); err != nil {
		_ = temp.Close()
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	linkedResourcePublish.Lock()
	defer linkedResourcePublish.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// A concurrent caller may already have published the same complete bytes.
	// Never replace or remove that caller's resource, including on failure.
	if present, err := exists(); present || err != nil {
		return key, err
	}
	if err := root.Rename(tempName, key); err != nil {
		return "", err
	}
	return key, nil
}

func linkedFileID(dataRoot, sessionID, path string) string {
	hostname, _ := os.Hostname()
	sum := sha256.Sum256([]byte(hostname + "\x00" + dataRoot + "\x00" + sessionID + "\x00" + path))
	return "linked:" + hex.EncodeToString(sum[:])
}

func (e *Engine) openWorkspaceLinkedFile(cwd, path string) (*os.File, string, int64, error) {
	outside := errors.New("linked file must stay within the source session working directory")
	if !filepath.IsAbs(cwd) {
		return nil, "", 0, outside
	}
	canonical, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, "", 0, err
	}
	name := path
	if filepath.IsAbs(path) {
		name, err = filepath.Rel(cwd, path)
		if err != nil || !filepath.IsLocal(name) {
			name, err = filepath.Rel(canonical, path)
			if err != nil || !filepath.IsLocal(name) {
				return nil, "", 0, outside
			}
		}
	}
	if !filepath.IsLocal(name) {
		return nil, "", 0, outside
	}
	name, err = workspaceRelativePath(filepath.ToSlash(filepath.Clean(name)))
	if err != nil {
		return nil, "", 0, err
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return nil, "", 0, err
	}
	defer root.Close()
	absolute, err := filepath.EvalSymlinks(filepath.Join(canonical, name))
	if err != nil {
		return nil, "", 0, errors.New("linked file is unavailable")
	}
	resolved, err := filepath.Rel(canonical, absolute)
	if err != nil || !filepath.IsLocal(resolved) {
		return nil, "", 0, outside
	}
	resolved, err = workspaceRelativePath(filepath.ToSlash(resolved))
	if err != nil {
		return nil, "", 0, err
	}
	file, size, err := e.openWorkspaceFile(root, resolved)
	return file, absolute, size, err
}

func (e *Engine) openLocalLinkedFile(cwd, name string) (*os.File, string, int64, error) {
	path := name
	relative := !filepath.IsAbs(path)
	if relative {
		if cwd == "" || !filepath.IsLocal(name) {
			return nil, "", 0, errors.New("relative file path must stay within the source session working directory")
		}
		path = filepath.Join(cwd, name)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, "", 0, err
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, "", 0, err
	}
	if e.isCredentialFile(absolute) {
		return nil, "", 0, errLinkedFileCredential
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, "", 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, "", 0, errors.New("linked file must be a regular file")
	}
	var file *os.File
	if relative {
		root, err := os.OpenRoot(cwd)
		if err != nil {
			return nil, "", 0, err
		}
		defer root.Close()
		file, err = openWorkspaceReadFile(root, name)
		if err != nil {
			return nil, "", 0, err
		}
	} else {
		file, err = os.Open(absolute)
		if err != nil {
			return nil, "", 0, err
		}
	}
	opened, err := file.Stat()
	switch {
	case err != nil:
	case !opened.Mode().IsRegular() || !os.SameFile(info, opened):
		err = errors.New("linked file changed while opening it")
	case e.workspaceFileCredential(opened):
		err = errLinkedFileCredential
	default:
		return file, absolute, opened.Size(), nil
	}
	file.Close()
	return nil, "", 0, err
}

func linkedWithin(root, path string) bool {
	if root == "" {
		return false
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(canonical, path)
	return err == nil && filepath.IsLocal(relative)
}

func sameLinkedPath(a, b string) bool {
	relative, err := filepath.Rel(a, b)
	return err == nil && relative == "."
}

func linkedImageFormat(extension string) string {
	switch extension {
	case ".png":
		return "png"
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".gif":
		return "gif"
	case ".webp":
		return "webp"
	case ".bmp":
		return "bmp"
	case ".tif", ".tiff":
		return "tiff"
	case ".svg":
		return "svg"
	}
	return ""
}

func validateLinkedImage(ctx context.Context, data []byte, expected string) error {
	if expected == "svg" {
		decoder := xml.NewDecoder(linkedContextReader{ctx: ctx, reader: bytes.NewReader(data)})
		root, depth := false, 0
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				if root && depth == 0 {
					return nil
				}
				return errors.New("invalid SVG image")
			}
			if err != nil {
				return fmt.Errorf("invalid SVG image: %w", err)
			}
			switch token := token.(type) {
			case xml.StartElement:
				if depth == 0 {
					if root || token.Name.Local != "svg" || token.Name.Space != "" && token.Name.Space != "http://www.w3.org/2000/svg" {
						return errors.New("invalid SVG root")
					}
					root = true
				}
				depth++
			case xml.EndElement:
				depth--
			case xml.Directive:
				return errors.New("SVG directives are not supported")
			case xml.CharData:
				if depth == 0 && len(bytes.TrimSpace(token)) != 0 {
					return errors.New("invalid text outside SVG root")
				}
			}
		}
	}
	config, actual, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("invalid linked image: %w", err)
	}
	if actual != expected {
		return errors.New("linked image format does not match its extension")
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > contracts.MaxAttachmentImageDimension ||
		config.Height > contracts.MaxAttachmentImageDimension || int64(config.Width)*int64(config.Height) > contracts.MaxAttachmentImagePixels {
		return errors.New("linked image dimensions are too large")
	}
	if _, _, err := image.Decode(linkedContextReader{ctx: ctx, reader: bytes.NewReader(data)}); err != nil {
		return fmt.Errorf("invalid linked image: %w", err)
	}
	return ctx.Err()
}

type linkedContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r linkedContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// credentialFiles are private application files excluded from workspace access.
// They include credential stores and the separate application usage projection.
var credentialFiles = []string{
	"engine.json",
	sessionstore.StatisticsFile,
	"connection.json",
	"server.json",
	"settings.json",
	"models.json",
	"credentials.json",
	"mcp.json",
	"mcp-credentials.json",
	"host-signing-key.json",
	"devices.json",
	"tls/tls-key.pem",
	"pairing-code",
	"remote-access.json",
	"local-sharing.json",
	resourceCatalogFile,
}

// isCredentialFile compares a resolved path with the host's credential paths.
func (e *Engine) isCredentialFile(path string) bool {
	dir := filepath.Dir(path)
	if strings.EqualFold(filepath.Base(dir), ".gcode") && strings.EqualFold(filepath.Base(path), "credentials.json") {
		return true
	}
	return e.anyCredentialPath(func(candidate string) bool {
		return sameLinkedPath(candidate, path)
	})
}

func (e *Engine) anyCredentialPath(match func(string) bool) bool {
	for _, name := range credentialFiles {
		if match(filepath.Join(e.storage.ConfigDirectory(), name)) {
			return true
		}
	}
	return slices.ContainsFunc(e.credentialPaths, match)
}
