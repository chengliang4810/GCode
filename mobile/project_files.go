package main

import (
	"context"
	"slices"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

var projectFilesFor = (*link).projectFiles
var projectPreviewFor = (*link).previewProjectFile

type filesState struct {
	root      string
	files     []contracts.File
	loaded    bool
	loading   bool
	truncated bool
	problem   string
}

type filePreviewState struct {
	path            string
	content         string
	loading         bool
	unavailable     bool
	problem         string
	downloading     bool
	downloadProblem string
}

type fileScreenState struct {
	project, directory string
	listing            filesState
	preview            filePreviewState
	terminal           *fileTerminal
}

func (a *app) fileScreen() fileScreenState {
	view := fileScreenState{project: a.fileProjectID, directory: a.fileDir, listing: a.files, preview: a.filePreview}
	if t := a.fileTerminal; t != nil && t.visible {
		view.terminal = t
	}
	return view
}

func (a *app) fileScreenUpdates() *ui.Signal[fileScreenState] {
	if a.fileViewState == nil {
		a.fileViewState = ui.NewSignalFunc(a.fileScreen(), func(a, b fileScreenState) bool {
			return a.project == b.project && a.directory == b.directory && a.preview == b.preview &&
				a.terminal == b.terminal && a.listing.root == b.listing.root && a.listing.loaded == b.listing.loaded &&
				a.listing.loading == b.listing.loading && a.listing.truncated == b.listing.truncated &&
				a.listing.problem == b.listing.problem && slices.Equal(a.listing.files, b.listing.files)
		})
	}
	return a.fileViewState
}

func (a *app) syncFilesView() {
	if a.fileViewState != nil {
		a.fileViewState.Set(a.fileScreen())
	}
}

func (a *app) openProject(id string) {
	a.deviceNavigation().resumeSession = ""
	a.projectID = id
	a.screen = screenSessions
	a.repaint()
}

func (a *app) closeProject() {
	a.projectID = ""
	a.repaint()
}

func (a *app) resetProjectNavigation() {
	a.projectID = ""
	a.projectQuery.Set("")
	a.closeFileProject()
}

func (a *app) closeFileProject() {
	a.hideFileTerminal()
	a.cancelFileRequest()
	a.fileProjectID = ""
	a.fileDir = ""
	a.files = filesState{}
	a.filePreview = filePreviewState{}
}

func (a *app) openFiles() {
	a.screen = screenFiles
	a.notice = ""
	a.restoreFileDirectory()
	a.repaint()
}

func (a *app) openFileProject(id string) {
	if id == "" || id == unassignedProjectID {
		return
	}
	a.fileProjectID = id
	a.openFiles()
	a.openFileDir("")
}

func (a *app) openFileDir(dir string) {
	if a.fileProjectID == "" {
		return
	}
	navigation := a.deviceNavigation()
	navigation.fileProject, navigation.fileDir = a.fileProjectID, dir
	a.fileDir = dir
	a.filePreview = filePreviewState{}
	a.files = filesState{loading: true}
	a.repaint()
	request := contracts.ProjectPathRequest{ProjectID: a.fileProjectID, Path: dir}
	a.fetchProjectFile(func(ctx context.Context, l *link) func() {
		result, err := projectFilesFor(l, ctx, request)
		return func() {
			if err != nil {
				a.files = filesState{problem: a.describe(err)}
				return
			}
			a.files = filesState{root: result.Root, files: result.Files, loaded: true, truncated: result.Truncated}
		}
	})
}

func (a *app) openProjectFile(file string) {
	if a.fileProjectID == "" || file == "" {
		return
	}
	a.filePreview = filePreviewState{path: file, loading: true}
	a.repaint()
	request := contracts.ProjectPathRequest{ProjectID: a.fileProjectID, Path: file}
	a.fetchProjectFile(func(ctx context.Context, l *link) func() {
		preview, err := projectPreviewFor(l, ctx, request)
		return func() {
			a.filePreview.loading = false
			if err != nil {
				a.filePreview.problem = a.describe(err)
				return
			}
			a.filePreview.content = preview.Content
			a.filePreview.unavailable = preview.Unavailable
		}
	})
}

func (a *app) refreshFiles() {
	if a.filePreview.path != "" {
		a.openProjectFile(a.filePreview.path)
		return
	}
	a.openFileDir(a.fileDir)
}

func (a *app) upFiles() {
	switch {
	case a.filePreview.path != "":
		a.cancelFileRequest()
		a.filePreview = filePreviewState{}
	case a.fileDir != "":
		a.openFileDir(parentDir(a.fileDir))
		return
	default:
		navigation := a.deviceNavigation()
		navigation.fileProject, navigation.fileDir = "", ""
		a.closeFileProject()
	}
	a.repaint()
}

func (a *app) cancelFileRequest() {
	a.fileRequestID++
	if a.cancelFile != nil {
		a.cancelFile()
		a.cancelFile = nil
	}
}

// File jobs capture the host and request before leaving the UI thread. An
// obsolete result cannot replace a newer directory, preview or device.
func (a *app) fetchProjectFile(fetch func(context.Context, *link) func()) {
	a.runProjectFile(30*time.Second, fetch)
}

func (a *app) runProjectFile(timeout time.Duration, fetch func(context.Context, *link) func()) {
	a.cancelFileRequest()
	requestID, l := a.fileRequestID, a.link
	ctx, cancel := fileRequestContext(timeout)
	a.cancelFile = cancel
	read := func() {
		defer cancel()
		apply := fetch(ctx, l)
		a.update(func() {
			if a.link != l || a.fileRequestID != requestID {
				return
			}
			a.cancelFile = nil
			apply()
		})
	}
	if a.win == nil {
		read()
		return
	}
	go read()
}
