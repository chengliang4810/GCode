package engine

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/filepreview"
)

const workspacePreviewLimit = 1 << 20

var _ contracts.ProjectFilesService = (*Engine)(nil)
var _ contracts.SessionDirectoryService = (*Engine)(nil)

type workspaceBrowseRequest struct {
	projectID string
	sessionID string
	path      string
}

func workspaceRelativePath(relative string) (string, error) {
	if relative == "" {
		return ".", nil
	}
	if relative == "." || !fs.ValidPath(relative) || strings.ContainsAny(relative, "\\\x00") {
		return "", errors.New("invalid workspace-relative path")
	}
	for _, part := range strings.Split(relative, "/") {
		if strings.EqualFold(part, ".git") {
			return "", errors.New("Git metadata is unavailable")
		}
	}
	return filepath.Localize(relative)
}

func (e *Engine) projectFileWorkspace(ctx context.Context, projectID string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return "", err
	}
	for _, project := range e.state.Projects {
		if project.ID == projectID && project.Path != "" {
			return project.Path, nil
		}
	}
	return "", errors.New("project folder is unavailable")
}

func (e *Engine) browseWorkspaceRoot(ctx context.Context, request workspaceBrowseRequest) (*os.Root, string, error) {
	if request.sessionID != "" {
		session, err := e.sessionFileWorkspace(ctx, request.sessionID)
		if err != nil {
			return nil, "", err
		}
		if !filepath.IsAbs(session.CWD) {
			return nil, "", errors.New("session working directory is not absolute")
		}
		root, err := os.OpenRoot(session.CWD)
		return root, session.ProjectID, err
	}
	if request.projectID == "" {
		return nil, "", errors.New("a workspace scope is required")
	}
	directory, err := e.projectFileWorkspace(ctx, request.projectID)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(directory)
	return root, request.projectID, err
}

func (e *Engine) ListProjectFiles(ctx context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilesResult, error) {
	return e.listWorkspaceDirectory(ctx, workspaceBrowseRequest{projectID: request.ProjectID, path: request.Path})
}

func (e *Engine) ListSessionDirectory(ctx context.Context, request contracts.SessionPathRequest) (contracts.ProjectFilesResult, error) {
	return e.listWorkspaceDirectory(ctx, workspaceBrowseRequest{sessionID: request.SessionID, path: request.Path})
}

func (e *Engine) listWorkspaceDirectory(ctx context.Context, request workspaceBrowseRequest) (contracts.ProjectFilesResult, error) {
	return runDirectoryQuery(ctx, &hostDirectoryBrowser, "", func(ctx context.Context) (contracts.ProjectFilesResult, error) {
		name, err := workspaceRelativePath(request.path)
		if err != nil {
			return contracts.ProjectFilesResult{}, err
		}
		root, projectID, err := e.browseWorkspaceRoot(ctx, request)
		if err != nil {
			return contracts.ProjectFilesResult{}, err
		}
		defer root.Close()
		return listWorkspaceFolder(ctx, root, workspaceFolder{projectID: projectID, name: name, relative: request.path})
	})
}

type workspaceFolder struct {
	projectID string
	name      string
	relative  string
}

func listWorkspaceFolder(ctx context.Context, root *os.Root, target workspaceFolder) (contracts.ProjectFilesResult, error) {
	folder, err := root.Open(target.name)
	if err != nil {
		return contracts.ProjectFilesResult{}, err
	}
	defer folder.Close()
	entries, err := folder.ReadDir(contracts.DirectoryScanLimit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return contracts.ProjectFilesResult{}, err
	}
	result := contracts.ProjectFilesResult{Root: root.Name(), Files: make([]contracts.File, 0, min(len(entries), contracts.DirectoryResultLimit))}
	for _, item := range entries {
		if err := ctx.Err(); err != nil {
			return contracts.ProjectFilesResult{}, err
		}
		if !workspaceEntryVisible(item) {
			continue
		}
		kind := "file"
		if item.IsDir() {
			kind = "directory"
		}
		result.Files = append(result.Files, contracts.File{
			ProjectID: target.projectID,
			Path:      path.Join(target.relative, item.Name()),
			Name:      item.Name(),
			Kind:      kind,
			ReadOnly:  true,
		})
	}
	slices.SortFunc(result.Files, func(a, b contracts.File) int {
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		if order := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); order != 0 {
			return order
		}
		return strings.Compare(a.Name, b.Name)
	})
	result.Truncated = len(entries) > contracts.DirectoryScanLimit || len(result.Files) > contracts.DirectoryResultLimit
	result.Files = result.Files[:min(len(result.Files), contracts.DirectoryResultLimit)]
	return result, nil
}

func workspaceEntryVisible(item fs.DirEntry) bool {
	name := item.Name()
	return (item.IsDir() || item.Type().IsRegular()) &&
		utf8.ValidString(name) && !strings.ContainsRune(name, '\\') && !strings.EqualFold(name, ".git")
}

func (e *Engine) PreviewProjectFile(ctx context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilePreview, error) {
	return e.previewWorkspaceFile(ctx, workspaceBrowseRequest{projectID: request.ProjectID, path: request.Path})
}

func (e *Engine) PreviewSessionFile(ctx context.Context, request contracts.SessionPathRequest) (contracts.ProjectFilePreview, error) {
	return e.previewWorkspaceFile(ctx, workspaceBrowseRequest{sessionID: request.SessionID, path: request.Path})
}

func (e *Engine) previewWorkspaceFile(ctx context.Context, request workspaceBrowseRequest) (contracts.ProjectFilePreview, error) {
	return runDirectoryQuery(ctx, &hostDirectoryBrowser, "", func(ctx context.Context) (contracts.ProjectFilePreview, error) {
		name, err := workspaceRelativePath(request.path)
		if err != nil {
			return contracts.ProjectFilePreview{}, err
		}
		root, _, err := e.browseWorkspaceRoot(ctx, request)
		if err != nil {
			return contracts.ProjectFilePreview{}, err
		}
		defer root.Close()
		return e.readWorkspacePreview(ctx, root, name)
	})
}

var _ contracts.ProjectFileDownloadService = (*Engine)(nil)

func (e *Engine) ReadProjectFileDownload(ctx context.Context, request contracts.ProjectPathRequest) ([]byte, error) {
	return runDirectoryQuery(ctx, &hostDirectoryBrowser, "", func(ctx context.Context) ([]byte, error) {
		file, size, err := e.openWorkspaceDownload(ctx, workspaceBrowseRequest{projectID: request.ProjectID, path: request.Path})
		if err != nil {
			return nil, err
		}
		defer file.Close()
		return readBoundedWorkspaceFile(ctx, file, size, contracts.ProjectFileDownloadLimit)
	})
}

var _ contracts.WorkspaceFileStreamService = (*Engine)(nil)

func (e *Engine) OpenProjectFile(ctx context.Context, request contracts.ProjectPathRequest) (io.ReadCloser, int64, error) {
	return e.openWorkspaceStream(ctx, workspaceBrowseRequest{projectID: request.ProjectID, path: request.Path})
}

func (e *Engine) OpenSessionFile(ctx context.Context, request contracts.SessionPathRequest) (io.ReadCloser, int64, error) {
	return e.openWorkspaceStream(ctx, workspaceBrowseRequest{sessionID: request.SessionID, path: request.Path})
}

func (e *Engine) openWorkspaceStream(ctx context.Context, request workspaceBrowseRequest) (io.ReadCloser, int64, error) {
	type openedFile struct {
		file *os.File
		size int64
	}
	result, err := runDirectoryQuery(ctx, &hostDirectoryBrowser, "", func(ctx context.Context) (openedFile, error) {
		file, size, err := e.openWorkspaceDownload(ctx, request)
		return openedFile{file: file, size: size}, err
	}, func(result openedFile) {
		if result.file != nil {
			result.file.Close()
		}
	})
	if err != nil {
		return nil, 0, err
	}
	return result.file, result.size, nil
}

func (e *Engine) openWorkspaceDownload(ctx context.Context, request workspaceBrowseRequest) (*os.File, int64, error) {
	root, _, err := e.browseWorkspaceRoot(ctx, request)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	name := request.path
	if request.sessionID == "" && filepath.IsAbs(name) {
		name, err = filepath.Rel(root.Name(), name)
		if err != nil {
			return nil, 0, err
		}
		name = filepath.ToSlash(name)
	}
	name, err = workspaceRelativePath(name)
	if err != nil {
		return nil, 0, err
	}
	parent, base, err := workspaceDownloadParent(root, name)
	if err != nil {
		return nil, 0, err
	}
	if parent != root {
		defer parent.Close()
	}
	return e.openWorkspaceFile(parent, base)
}

// Walk real directories so an alias cannot expose excluded Git metadata.
func workspaceDownloadParent(root *os.Root, name string) (*os.Root, string, error) {
	parts := strings.Split(name, string(filepath.Separator))
	parent := root
	for _, part := range parts[:len(parts)-1] {
		next, err := openWorkspaceDownloadDirectory(parent, part)
		if parent != root {
			parent.Close()
		}
		if err != nil {
			return nil, "", err
		}
		parent = next
	}
	return parent, parts[len(parts)-1], nil
}

func openWorkspaceDownloadDirectory(parent *os.Root, name string) (*os.Root, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("download path must use real directories")
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := child.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		child.Close()
		return nil, errors.New("directory changed while opening it")
	}
	return child, nil
}

func (e *Engine) readWorkspacePreview(ctx context.Context, root *os.Root, name string) (contracts.ProjectFilePreview, error) {
	file, size, err := e.openWorkspaceFile(root, name)
	if err != nil {
		return contracts.ProjectFilePreview{}, err
	}
	defer file.Close()
	data, err := readBoundedWorkspaceFile(ctx, file, size, workspacePreviewLimit)
	if errors.Is(err, errWorkspaceFileTooLarge) {
		return contracts.ProjectFilePreview{Unavailable: true}, nil
	}
	if err != nil {
		return contracts.ProjectFilePreview{}, err
	}
	if filepreview.External(name, data) || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return contracts.ProjectFilePreview{Unavailable: true}, nil
	}
	return contracts.ProjectFilePreview{Content: string(data)}, nil
}

func (e *Engine) openWorkspaceFile(root *os.Root, name string) (*os.File, int64, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("only regular workspace files can be read")
	}
	absolute, err := filepath.EvalSymlinks(filepath.Join(root.Name(), name))
	if err != nil {
		return nil, 0, err
	}
	if e.isCredentialFile(absolute) {
		return nil, 0, errors.New("application credential files cannot be read")
	}
	file, err := openWorkspaceReadFile(root, name)
	if err != nil {
		return nil, 0, err
	}
	openedInfo, err := file.Stat()
	switch {
	case err != nil:
	case !openedInfo.Mode().IsRegular() || !os.SameFile(info, openedInfo):
		err = errors.New("file changed while opening it")
	case e.workspaceFileCredential(openedInfo):
		err = errors.New("application credential files cannot be read")
	default:
		return file, openedInfo.Size(), nil
	}
	file.Close()
	return nil, 0, err
}

var errWorkspaceFileTooLarge = errors.New("workspace file exceeds the size limit")

func readBoundedWorkspaceFile(ctx context.Context, file io.Reader, size, limit int64) ([]byte, error) {
	if size > limit {
		return nil, errWorkspaceFileTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(linkedContextReader{ctx: ctx, reader: file}, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errWorkspaceFileTooLarge
	}
	return data, nil
}

// Compare the opened handle as well as its name, which can be an alias or
// can change between the path check and the actual read.
func (e *Engine) workspaceFileCredential(opened fs.FileInfo) bool {
	for _, name := range credentialFiles {
		credential, err := os.Stat(filepath.Join(e.storage.ConfigDirectory(), name))
		if err == nil && os.SameFile(opened, credential) {
			return true
		}
	}
	return false
}
