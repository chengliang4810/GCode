package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"gcode/internal/attachmentio"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/filepreview"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const LinkedTextLimit = 16 << 20

var ErrLinkedFileCredential = errors.New("linked file is an application credential store")

type LinkSource struct {
	Session  contracts.Session
	Project  contracts.Project
	Files    []contracts.File
	DataRoot string
	RootID   string
	Confined bool
}

func (e *Files) ReadLink(ctx context.Context, request contracts.LinkedFileRequest, origin LinkSource) (contracts.LinkedFileResult, error) {
	var result contracts.LinkedFileResult
	session, project, files := origin.Session, origin.Project, origin.Files
	dataRoot, rootID := origin.DataRoot, origin.RootID
	open := e.openLocalLinkedFile
	if origin.Confined {
		open = e.openWorkspaceLinkedFile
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
	limit := int64(LinkedTextLimit)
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
		Name: filepath.Base(absolute), Kind: "file", Loaded: true, ReadOnly: true, Version: Version(data),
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
			key, err := e.cacheLinkedFile(ctx, dataRoot, extension, data)
			if err != nil {
				return result, err
			}
			file.AssetRef = attachmentio.ManagedRef(rootID, key)
			return contracts.LinkedFileResult{File: file, AbsolutePath: filepath.ToSlash(absolute)}, nil
		}
		file.Content = string(data)
	} else {
		if err := validateLinkedImage(ctx, data, imageFormat); err != nil {
			return result, err
		}
		file.Kind = "image"
		key, err := e.cacheLinkedFile(ctx, dataRoot, extension, data)
		if err != nil {
			return result, err
		}
		file.AssetRef = attachmentio.ManagedRef(rootID, key)
	}

	return contracts.LinkedFileResult{File: file, AbsolutePath: filepath.ToSlash(absolute)}, nil
}

func (e *Files) cacheLinkedFile(ctx context.Context, directory, extension string, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	key := "linked-" + hex.EncodeToString(sum[:]) + extension
	root, err := attachmentio.EnsureUploads(directory)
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
	e.publish.Lock()
	defer e.publish.Unlock()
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

func (e *Files) openWorkspaceLinkedFile(cwd, path string) (*os.File, string, int64, error) {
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
	name, err = RelativePath(filepath.ToSlash(filepath.Clean(name)))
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
	resolved, err = RelativePath(filepath.ToSlash(resolved))
	if err != nil {
		return nil, "", 0, err
	}
	file, size, err := e.OpenFile(root, resolved)
	return file, absolute, size, err
}

func (e *Files) openLocalLinkedFile(cwd, name string) (*os.File, string, int64, error) {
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
		return nil, "", 0, ErrLinkedFileCredential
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
		file, err = OpenReadOnly(root, name)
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
	case e.IsCredential(opened):
		err = ErrLinkedFileCredential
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
