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

func (e *Engine) readWorkspacePreview(ctx context.Context, root *os.Root, name string) (contracts.ProjectFilePreview, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return contracts.ProjectFilePreview{}, err
	}
	if !info.Mode().IsRegular() {
		return contracts.ProjectFilePreview{}, errors.New("only regular text files can be previewed")
	}
	if info.Size() > workspacePreviewLimit {
		return contracts.ProjectFilePreview{}, errors.New("file is too large to preview")
	}
	absolute, err := filepath.EvalSymlinks(filepath.Join(root.Name(), name))
	if err != nil {
		return contracts.ProjectFilePreview{}, err
	}
	if e.isCredentialFile(absolute) {
		return contracts.ProjectFilePreview{}, errors.New("application credential files cannot be previewed")
	}
	file, err := root.Open(name)
	if err != nil {
		return contracts.ProjectFilePreview{}, err
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil {
		return contracts.ProjectFilePreview{}, err
	}
	if !openedInfo.Mode().IsRegular() || !os.SameFile(info, openedInfo) {
		return contracts.ProjectFilePreview{}, errors.New("file changed while opening it")
	}
	if e.workspacePreviewCredential(openedInfo) {
		return contracts.ProjectFilePreview{}, errors.New("application credential files cannot be previewed")
	}
	data, err := io.ReadAll(io.LimitReader(linkedContextReader{ctx: ctx, reader: file}, workspacePreviewLimit+1))
	if err != nil {
		return contracts.ProjectFilePreview{}, err
	}
	if len(data) > workspacePreviewLimit {
		return contracts.ProjectFilePreview{}, errors.New("file is too large to preview")
	}
	if filepreview.External(name, data) || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return contracts.ProjectFilePreview{}, errors.New("only UTF-8 text files can be previewed")
	}
	return contracts.ProjectFilePreview{Content: string(data)}, nil
}

// Compare the opened handle as well as its name, which can be an alias or
// can change between the path check and the actual read.
func (e *Engine) workspacePreviewCredential(opened fs.FileInfo) bool {
	for _, name := range credentialFiles {
		credential, err := os.Stat(filepath.Join(e.storage.ConfigDirectory(), name))
		if err == nil && os.SameFile(opened, credential) {
			return true
		}
	}
	return false
}
