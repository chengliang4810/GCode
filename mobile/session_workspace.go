package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

// The workspace sits over the existing conversation, keeping its subscription,
// scroll and composer mounted. Only the host resolves its working directory.
type sessionWorkspace struct {
	open      *ui.Signal[bool]
	revision  *ui.Signal[uint64]
	owner     *link
	sessionID string
	dir       string
	listing   filesState
	preview   filePreviewState
	requestID uint64
	cancel    context.CancelFunc
}

var sessionDirectoryFor = (*link).sessionDirectory
var sessionPreviewFor = (*link).previewSessionFile

func (a *app) sessionWorkspaceEntry(k tokens) {
	if a.openSession == "" {
		return
	}
	// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
	barIcon(k, "folder", a.t("Work area"), !a.link.connected(), a.openSessionWorkspace)
}

func (a *app) openSessionWorkspace() {
	if a.openSession == "" || !a.link.connected() {
		return
	}
	w := &a.workspace
	w.owner, w.sessionID = a.link, a.openSession
	w.open.Set(true)
	a.openSessionDirectory("")
}

func (a *app) closeSessionWorkspace() {
	a.workspace.open.Set(false)
	a.workspace.cancelPending()
	a.repaint()
}

func (a *app) sessionWorkspaceSheet(k tokens) {
	w := &a.workspace
	if w.owner != nil && (w.owner != a.link || w.sessionID != a.openSession || a.screen != screenTranscript) {
		w.open.Set(false)
		w.cancelPending()
		*w = sessionWorkspace{open: w.open, revision: w.revision, requestID: w.requestID}
	}
	title := a.t("Work area")
	phoneBottomSheet(k, w.open, title, func() {
		ui.DynamicOn(w.revision.Get, func(_ uint64) {
			opts := barOptions{Title: title, Trailing: func() {
				// TODO(mygo 1.0): barEntry no longer takes a context: give the key to the element it makes with .Key
				barEntry(k, barEntryOptions{Label: a.t("Done"), OnClick: a.closeSessionWorkspace})
			}}
			if w.preview.path != "" || w.dir != "" {
				opts.Leading = func() {
					// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
					barIcon(k, "alt-arrow-left", a.t("Up"), false, a.upSessionWorkspace)
				}
			}
			phoneBar(k, opts)
			if w.preview.path != "" {
				a.previewView(k, "workspace-preview:"+w.sessionID, w.preview, a.refreshSessionWorkspace, func() {
					a.downloadWorkspaceFile(&w.preview, "", w.sessionID, a.runSessionFile)
				})
				return
			}
			label := w.dir
			if label == "" {
				label = w.listing.root
			}
			a.directoryView(k, directoryViewOptions{
				id: "workspace-files:" + w.sessionID, path: w.dir, label: label,
				loadingLabel: a.t("Loading working directory…"), listing: w.listing,
				refresh: a.refreshSessionWorkspace, openDir: a.openSessionDirectory, openFile: a.openSessionFile,
			})
		})
	})
	ui.Watch(w.open.Get, func(open, _ bool) {
		if !open {
			w.cancelPending()
		}
	})
}

func (a *app) openSessionDirectory(dir string) {
	w := &a.workspace
	if !w.open.Get() {
		return
	}
	w.dir, w.listing, w.preview = dir, filesState{loading: true}, filePreviewState{}
	request := contracts.SessionPathRequest{SessionID: w.sessionID, Path: dir}
	a.readSessionWorkspace(func(ctx context.Context, l *link) func() {
		result, err := sessionDirectoryFor(l, ctx, request)
		return func() {
			if err != nil {
				w.listing = filesState{problem: a.describe(err)}
				return
			}
			w.listing = filesState{root: result.Root, files: result.Files, loaded: true, truncated: result.Truncated}
		}
	})
}

func (a *app) openSessionFile(path string) {
	w := &a.workspace
	if !w.open.Get() || path == "" {
		return
	}
	w.preview = filePreviewState{path: path, loading: true}
	request := contracts.SessionPathRequest{SessionID: w.sessionID, Path: path}
	a.readSessionWorkspace(func(ctx context.Context, l *link) func() {
		result, err := sessionPreviewFor(l, ctx, request)
		return func() {
			w.preview.loading = false
			if err != nil {
				w.preview.problem = a.describe(err)
				return
			}
			w.preview.content = result.Content
			w.preview.unavailable = result.Unavailable
		}
	})
}

func (a *app) upSessionWorkspace() {
	w := &a.workspace
	if w.preview.path != "" {
		w.cancelPending()
		w.preview = filePreviewState{}
		w.changed()
		return
	}
	if w.dir != "" {
		a.openSessionDirectory(parentDir(w.dir))
	}
}

func (a *app) refreshSessionWorkspace() {
	if path := a.workspace.preview.path; path != "" {
		a.openSessionFile(path)
		return
	}
	a.openSessionDirectory(a.workspace.dir)
}

func (w *sessionWorkspace) changed() {
	w.revision.Update(func(revision uint64) uint64 { return revision + 1 })
}

func (w *sessionWorkspace) cancelPending() {
	if w.cancel != nil {
		w.requestID++
		w.cancel()
		w.cancel = nil
	}
}

func (a *app) readSessionWorkspace(fetch func(context.Context, *link) func()) {
	a.runSessionFile(30*time.Second, fetch)
}

func (a *app) runSessionFile(timeout time.Duration, fetch func(context.Context, *link) func()) {
	w := &a.workspace
	w.cancelPending()
	w.requestID++
	requestID, owner := w.requestID, w.owner
	ctx, cancel := fileRequestContext(timeout)
	w.cancel = cancel
	w.changed()
	read := func() {
		defer cancel()
		apply := fetch(ctx, owner)
		a.update(func() {
			if !w.open.Get() || a.screen != screenTranscript || w.sessionID != a.openSession ||
				a.link != owner || w.requestID != requestID {
				return
			}
			w.cancel = nil
			apply()
			w.changed()
		})
	}
	if a.win == nil {
		read()
		return
	}
	go read()
}

func (l *link) sessionDirectory(ctx context.Context, req contracts.SessionPathRequest) (contracts.ProjectFilesResult, error) {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return contracts.ProjectFilesResult{}, fail("Not connected to a host.")
	}
	result, err := client.ListSessionDirectory(ctx, req)
	if err != nil {
		return contracts.ProjectFilesResult{}, wrap(err, "The host could not list the working directory.")
	}
	return result, nil
}

func (l *link) previewSessionFile(ctx context.Context, req contracts.SessionPathRequest) (contracts.ProjectFilePreview, error) {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return contracts.ProjectFilePreview{}, fail("Not connected to a host.")
	}
	result, err := client.PreviewSessionFile(ctx, req)
	if err != nil {
		return contracts.ProjectFilePreview{}, wrap(err, "The host could not preview the file.")
	}
	return result, nil
}
