package desktop

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"gcode/internal/contracts"
	"github.com/egoist/mygo"
)

type externalFileStoreKey struct{}
type externalFileStore struct {
	mu     sync.Mutex
	closed bool
	paths  map[string]string
}

// The store belongs to a client lifetime. Immutable remote resources reuse a
// downloaded path, so repeated previews reuse the same workbench tab.
func externalFilesContext(ctx context.Context) context.Context {
	store := &externalFileStore{paths: make(map[string]string)}
	context.AfterFunc(ctx, func() {
		store.mu.Lock()
		defer store.mu.Unlock()
		store.closed = true
		for _, path := range store.paths {
			_ = os.RemoveAll(filepath.Dir(path))
		}
		store.paths = nil
	})
	return context.WithValue(ctx, externalFileStoreKey{}, store)
}

func (a *App) localProjectFolder(project contracts.Project) bool {
	return project.DeviceID == "local" && (a.state.Runtime == nil || !a.state.Runtime.Remote) &&
		filepath.IsAbs(filepath.FromSlash(project.Path))
}

func (a *App) openProjectFolder(project contracts.Project) {
	if !a.localProjectFolder(project) {
		return
	}
	notFolder := a.t("Project path is not a folder")
	a.backgroundTask(func() func() {
		path := filepath.FromSlash(project.Path)
		info, err := os.Stat(path)
		if err == nil {
			if !info.IsDir() {
				err = errors.New(notFolder)
			} else {
				err = mygo.Shell.OpenPath(path)
			}
		}
		return func() {
			if err != nil {
				a.setError(err.Error())
			}
		}
	})
}

func (a *App) openExternalWorkspaceFile(sessionID string, result contracts.LinkedFileResult) {
	config := a.linkConfig(sessionID, "", a.openURL)
	destination, ok := config.Resolve(result.AbsolutePath)
	if !ok {
		a.setError("Cannot resolve file")
		return
	}
	a.setError("")
	a.backgroundTask(func() func() {
		var path string
		path, err := resolveWorkspaceFile(a.ctx, a.service, sessionID, result, destination.Local)
		if err == nil {
			err = mygo.Shell.OpenPath(path)
		}
		return func() {
			if err != nil {
				a.setError(err.Error())
			}
		}
	})
}

// openPreviewWorkspaceFile opens a renderable file, such as HTML or PDF, in the
// right-column workspace's embedded browser.
func (a *App) openPreviewWorkspaceFile(sessionID string, result contracts.LinkedFileResult) {
	a.openPreviewFileWith(sessionID, result, a.workspace.OpenFilePreview)
}

// openPreviewFileWith opens a renderable file in the workbench that asked for
// it: the right-column workspace, or a workspace leaf's own workbench, so the
// preview lands in the leaf whose file link was followed. The preview never
// claims a remote host path is local: its resource is downloaded first.
func (a *App) openPreviewFileWith(sessionID string, result contracts.LinkedFileResult, open func(string, string) error) {
	config := a.linkConfig(sessionID, "", a.openURL)
	destination, ok := config.Resolve(result.AbsolutePath)
	if !ok {
		a.setError("Cannot resolve file")
		return
	}
	name := result.File.Name
	if name == "" {
		name = path.Base(result.AbsolutePath)
	}
	a.setError("")
	a.backgroundTask(func() func() {
		path, err := resolveWorkspaceFile(a.ctx, a.service, sessionID, result, destination.Local)
		return func() {
			if err == nil {
				err = open(path, name)
			}
			if err != nil {
				a.setError(err.Error())
			}
		}
	})
}

// resolveWorkspaceFile returns a path this machine can read. It downloads the
// host's resource when the earlier read carried no bytes.
func resolveWorkspaceFile(ctx context.Context, service contracts.Service, sessionID string, result contracts.LinkedFileResult, local bool) (string, error) {
	if local || result.File.AssetRef != "" {
		return externalFilePath(ctx, service, result, local)
	}
	reader, available := service.(contracts.LinkedFileService)
	if !available {
		return "", errors.New("file download is unavailable")
	}
	resolved, err := reader.ReadLinkedFile(ctx, contracts.LinkedFileRequest{SessionID: sessionID, Path: result.AbsolutePath})
	if err != nil {
		return "", err
	}
	return externalFilePath(ctx, service, resolved, local)
}

// Local files open in place. A remote host's path is never opened on the client;
// its immutable resource is copied to a private temporary directory instead.
func externalFilePath(ctx context.Context, service contracts.Service, result contracts.LinkedFileResult, local bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if local {
		return filepath.FromSlash(result.AbsolutePath), nil
	}
	store, _ := ctx.Value(externalFileStoreKey{}).(*externalFileStore)
	key := result.File.AssetRef + "\x00" + result.File.Name
	if store != nil {
		store.mu.Lock()
		cached, closed := store.paths[key], store.closed
		store.mu.Unlock()
		if closed {
			return "", context.Canceled
		}
		if cached != "" {
			return cached, nil
		}
	}
	reader, ok := service.(contracts.ResourceService)
	if !ok || result.File.AssetRef == "" {
		return "", errors.New("file download is unavailable")
	}
	name := result.File.Name
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return "", errors.New("invalid external file name")
	}
	data, err := reader.ReadResource(ctx, result.File.AssetRef)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if store != nil {
		store.mu.Lock()
		defer store.mu.Unlock()
		if store.closed || ctx.Err() != nil {
			return "", context.Canceled
		}
		if cached := store.paths[key]; cached != "" {
			return cached, nil
		}
	}
	directory, err := os.MkdirTemp("", "gcode-external-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		_ = os.RemoveAll(directory)
		return "", err
	}
	if store != nil {
		store.paths[key] = path
	} else {
		context.AfterFunc(ctx, func() { _ = os.RemoveAll(directory) })
	}
	return path, nil
}
