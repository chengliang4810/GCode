// Package workbench implements the native workspace surfaces of the desktop shell.
package workbench

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/filepreview"
	"gcode/internal/linktarget"
	"gcode/internal/linkui"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type surface struct{ kind, id, title string }

// FileDrag is an app-local workspace path, never a claim that a real local file
// exists. A composer may receive it as a file mention with ui.Drop[FileDrag].
type FileDrag struct {
	ID, ProjectID, Path string
	Directory           bool
	Others              []string
}

type document struct {
	file            contracts.File
	fileEpoch       string
	readEpoch       string
	editor          *editor.State
	loading         bool
	waitingIndex    bool
	navigation      *fileNavigation
	saving          *documentSave
	observedVersion uint64
	conflict        *contracts.File
	reloadOpen      *ui.Signal[bool]
	fileStatus      *ui.Signal[documentStatus]
	saveError       string
	checkingFile    bool
	closeAfterSave  bool
	afterClose      func()
	image           ui.ImageSource
	imageError      string
	imageGeneration uint64
	imageRevision   *ui.Signal[uint64]
	preview         bool
	previewSignal   *ui.Signal[bool]
	autosave        *time.Timer
	deleted         bool
	focus           bool
	viewer          ImageViewport
	sourceSession   string
	absolutePath    string
	linked          bool
	markdown        markdown.Options
	markdownAnchor  *ui.Signal[markdownAnchorRequest]
}

func (d *document) previewMode() *ui.Signal[bool] {
	if d.previewSignal == nil {
		d.previewSignal = ui.NewSignal(d.preview)
	}
	return d.previewSignal
}

func (d *document) setPreview(preview bool) {
	d.preview = preview
	if d.previewSignal != nil {
		d.previewSignal.Set(preview)
	}
}

type documentStatus struct {
	errorText                                        string
	checking, conflict, canReload, deleted, readOnly bool
	saving                                           bool
}

func (d *document) statusValue() documentStatus {
	return documentStatus{
		errorText: d.saveError, checking: d.checkingFile, conflict: d.conflict != nil,
		canReload: d.conflict != nil && d.conflict.Loaded && !d.deleted,
		deleted:   d.deleted, readOnly: d.file.ReadOnly,
		saving: d.saving != nil,
	}
}

func (d *document) status() *ui.Signal[documentStatus] {
	if d.fileStatus == nil {
		d.fileStatus = ui.NewSignal(d.statusValue())
	}
	return d.fileStatus
}

// Buffer.String normalizes line endings for display. WriteTo retains the
// original line endings for both the save and its acknowledgement.
func (d *document) fileText() string {
	return snapshotText(d.editor.Buffer.Snapshot())
}

func snapshotText(snapshot editor.Snapshot) string {
	var text strings.Builder
	_, _ = snapshot.WriteTo(&text)
	return text.String()
}

func (d *document) modified() bool {
	if d.editor == nil {
		return false
	}
	d.editor.Version()
	return d.editor.Buffer.Modified() || d.saving != nil
}

func (d *document) refreshStatus() {
	if d.fileStatus != nil {
		d.fileStatus.Set(d.statusValue())
	}
}

// State owns persistent widget state and native resources. Call Update for every
// committed backend snapshot, on the UI thread, before drawing. Dispatch may be
// supplied by the application to execute commands asynchronously.
type State struct {
	browserViews        *ui.Signal[uint64]
	browserPreviewID    string
	win                 *mygo.Window
	backend             contracts.Service
	ctx                 context.Context
	cancel              context.CancelFunc
	closed              atomic.Bool
	snapshot            contracts.Snapshot
	scopeID             string
	scopes              map[string]workspaceScope
	tabs                []surface
	active              int
	tabScroll           *ui.ScrollState
	tabSelection        *ui.Signal[int]
	tabsRevision        *ui.Signal[uint64]
	gitAvailable        *ui.Signal[bool]
	explorerRevision    *ui.Signal[uint64]
	tabTooltip          tabTooltipState
	revealTab           bool
	tabViewportWidth    float32
	systemDark          bool
	paletteCache        design.Tokens
	paletteID           string
	paletteAccent       string
	paletteDark         bool
	documents           map[string]*document
	diffs               map[string]*editor.DiffState
	fileChanges         []fileChange
	changesRevision     *ui.Signal[uint64]
	browsers            map[string]*browser
	peerViewer          *peerBrowser
	closedBrowsers      []browserPage
	loadedBrowsers      *browserOwner
	BrowserHistory      *BrowserHistory
	BrowserSessions     *BrowserSessions
	BrowserSaves        *BrowserSaves
	BrowserEnvironments *BrowserEnvironments
	terminals           map[string]*terminalView
	folders             *ui.Set[string]
	fileChildrenIndex   map[string][]fileNode
	fileByID            map[string]int
	fileIndexProject    string
	fileIndexHidden     bool
	projectFilesVersion uint64
	sessionFiles        sessionFileTree
	fileSearch          string
	search              fileSearchState
	recentFiles         []string
	pendingClose        *ui.Signal[string]
	Error               string
	ProjectID           string
	Dispatch            func(contracts.Operation, func(error) bool)
	OnOpenSession       func(string)
	OnOpenExternalFile  func(string, contracts.LinkedFileResult)
	// OnOpenFilePreview supplies the local path for a previewable file; a remote
	// host's resource is downloaded before the preview opens.
	OnOpenFilePreview     func(string, contracts.LinkedFileResult)
	OnSessionVisible      func(string)
	OnSessionHidden       func(string)
	OnCloseSession        func(string)
	RenderSession         func(string)
	RenderSessionAgents   func(string)
	RenderRequests        func(string)
	RenderBackgroundTasks func(string)
	RenderBackgroundTask  func(string)
	OnNewSideChat         func()
	CanNewSideChat        func() bool
	OnOpenSurface         func()
	OnCloseSurface        func()
	OnToggleExpand        func()
	OnAnnotation          func(contracts.Annotation)
	OnLinkConfig          func(sessionID, documentPath string) linkui.Config
	OnLinkError           func(error)
	nextAnnotation        uint32
	nextBrowser           int
	pendingTerminal       bool
	gitHistory            gitHistoryState
	historySearch         *ui.Signal[string]
	commitID              *ui.Signal[string]
	historyRevision       *ui.Signal[uint64]
	fileActionOpen        *ui.Signal[bool]
	fileAction            string
	fileActionID          string
	fileActionName        *ui.Signal[string]
	fileActionHost        *ui.Signal[string]
	fileActionPending     *ui.Signal[*contracts.ChangeFile]
	fileActionError       *ui.Signal[string]
	imageOpen             *ui.Signal[bool]
	imageID               string
	imageViewer           ImageViewport
	linkCancel            context.CancelFunc
	linkGeneration        uint64
	// OnFileDrag reports a workspace file row starting (held true) or ending
	// (held false) its drag: a host with drop targets over its own hit areas,
	// such as the shell's seam handles, steps them aside while a file travels.
	OnFileDrag func(held bool)
	// OnTabDrag reports a workspace tab chip starting or ending its drag, the
	// same way OnFileDrag does for file rows.
	OnTabDrag func(held bool)
	// OnTabsChanged reports that the workspace's tab list or active tab
	// changed: a workspace leaf persists what it shows when this fires.
	OnTabsChanged func()
	// OnForeignTabDrop hands a tab dragged from another workspace state to
	// the host: the chip under the pointer cannot reorder it, so the drop
	// goes to the leaf's own drop target (section 7).
	OnForeignTabDrop func(drag TabDrag, at ui.Point)
	// OnTerminalOpen reports whether this workspace may show a terminal: false
	// means another workspace or terminal leaf already shows it and took the
	// focus, so one terminal never opens a second view (section 9).
	OnTerminalOpen func(terminal string) bool
	// Host names this workspace's own view keys when several workspaces are on
	// screen at once (workspace leaves): the right-column workspace keeps the
	// empty default, so its keys are the ones it always had.
	Host string
	// tabQuiet suppresses OnTabsChanged while a batch of tab changes settles
	// (restoring, updating, removing or reordering): the batch's own
	// refreshTabs reports the change once.
	tabQuiet int
}

func New(win *mygo.Window, backend contracts.Service) *State {
	ctx, cancel := context.WithCancel(context.Background())
	return &State{
		changesRevision: ui.NewSignal(uint64(0)),
		browserViews:    ui.NewSignal(uint64(0)),
		tabScroll:       ui.NewScrollState(), tabSelection: ui.NewSignal(0), pendingClose: ui.NewSignal(""), historySearch: ui.NewSignal(""), commitID: ui.NewSignal(""), historyRevision: ui.NewSignal(uint64(0)),
		imageOpen: ui.NewSignal(false), fileActionOpen: ui.NewSignal(false),
		fileActionName: ui.NewSignal(""), fileActionHost: ui.NewSignal(""), fileActionError: ui.NewSignal(""),
		fileActionPending: ui.NewSignal[*contracts.ChangeFile](nil), win: win, backend: backend, ctx: ctx, cancel: cancel,
		documents: map[string]*document{}, diffs: map[string]*editor.DiffState{},
		browsers: map[string]*browser{}, terminals: map[string]*terminalView{}, folders: ui.NewSet[string](), scopes: map[string]workspaceScope{}}
}

// UpdateTranscript accepts a message-only projection without reconciling files,
// tabs and terminals that this event cannot change.
func (s *State) UpdateTranscript(snapshot contracts.Snapshot) {
	if !s.closed.Load() {
		s.snapshot = snapshot
	}
}

// Update never overwrites an unsaved local edit with an unrelated server edit.
func (s *State) Update(snapshot contracts.Snapshot) {
	if s.closed.Load() {
		return
	}
	appearanceChanged := s.snapshot.Settings.Appearance != snapshot.Settings.Appearance
	hiddenChanged := s.snapshot.Settings.Files.ShowHidden != snapshot.Settings.Files.ShowHidden
	filesChanged := !sameFileList(s.snapshot.Files, snapshot.Files)
	beforeScan := s.projectFileScan()
	if filesChanged {
		s.projectFilesVersion++
	}
	s.reconcileFileChanges(snapshot.Changes)
	s.releaseDeletedBrowsers(snapshot)
	s.snapshot = snapshot
	if filesChanged || hiddenChanged || s.fileIndexProject != s.ProjectID {
		s.invalidateFileIndex()
		s.refreshExplorer()
	} else if beforeScan != s.projectFileScan() {
		s.refreshExplorer()
	}
	if appearanceChanged {
		s.refreshTabs()
	}
	if s.gitAvailable != nil {
		s.gitAvailable.Set(s.hasGit())
	}
	s.refreshSessionFiles()
	s.syncFileSearch()
	s.refreshGitHistory(false)
	s.reconcileDocuments()
	liveTerminals := make(map[string]bool, len(snapshot.Terminals))
	for _, t := range snapshot.Terminals {
		liveTerminals[t.ID] = true
		if v := s.terminals[t.ID]; v != nil {
			v.meta = t
			s.configureTerminal(v)
		}
	}
	for id, v := range s.terminals {
		if liveTerminals[id] {
			continue
		}
		// A summary omits terminals belonging to sessions outside the subscription.
		if _, loaded := snapshot.Messages[v.meta.SessionID]; v.meta.SessionID != "" && !loaded {
			continue
		}
		v.close()
		delete(s.terminals, id)
		for i := len(s.tabs) - 1; i >= 0; i-- {
			if s.tabs[i].kind == "terminal" && s.tabs[i].id == id {
				s.removeTab(i)
			}
		}
	}
	if s.pendingTerminal {
		for _, t := range snapshot.Terminals {
			if s.terminals[t.ID] == nil && s.terminalInScope(t) {
				s.pendingTerminal = false
				s.openTerminal(t)
				break
			}
		}
	}
}

func (s *State) command(command contracts.Operation) {
	s.commandWithResult(command, nil)
}

func (s *State) commandWithResult(command contracts.Operation, finished func(error) bool) {
	if s.closed.Load() {
		return
	}
	if s.Dispatch != nil {
		s.Dispatch(command, finished)
		return
	}
	if s.backend == nil {
		err := errors.New(s.t("The workspace is not connected."))
		if finished == nil || !finished(err) {
			s.Error = err.Error()
		}
		return
	}
	err := command.Apply(s.ctx, s.backend)
	handled := finished != nil && finished(err)
	if err != nil {
		if !handled {
			s.Error = err.Error()
		}
		return
	}
	if snap, err := s.backend.Snapshot(s.ctx, s.VisibleSessionIDs()...); err == nil {
		s.Update(snap)
	} else {
		s.Error = err.Error()
	}
}

func (s *State) palette() design.Tokens {
	a := s.snapshot.Settings.Appearance
	dark := strings.EqualFold(a.Mode, "dark") || strings.EqualFold(a.Mode, "system") && s.systemDark
	id := a.ThemeID
	if id == "" {
		if dark {
			id = a.DarkThemeID
		} else {
			id = a.LightThemeID
		}
	}
	if s.paletteCache.ID == "" || s.paletteID != id || s.paletteDark != dark || s.paletteAccent != a.Accent {
		s.paletteCache = design.ApplyAccent(design.Palette(id, dark), a.Accent)
		s.paletteID, s.paletteDark, s.paletteAccent = id, dark, a.Accent
	}
	return s.paletteCache
}

func (s *State) tabUpdates() *ui.Signal[uint64] {
	if s.tabsRevision == nil {
		s.tabsRevision = ui.NewSignal(uint64(0))
	}
	return s.tabsRevision
}

func (s *State) refreshTabs() {
	if s.tabsRevision != nil {
		s.tabsRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
	s.tabsChanged()
}

// tabsChanged tells the host the tab list or its active tab moved, unless a
// batch that reports the change itself is still running.
func (s *State) tabsChanged() {
	if s.tabQuiet != 0 {
		return
	}
	s.saveBrowsers()
	if s.OnTabsChanged != nil {
		s.OnTabsChanged()
	}
}

// quietTabs runs fn while OnTabsChanged stays silent.
func (s *State) quietTabs(fn func()) {
	s.tabQuiet++
	defer func() { s.tabQuiet-- }()
	fn()
}

func (s *State) renameTab(index int, title string) {
	if s.tabs[index].title != title {
		s.tabs[index].title = title
		s.refreshTabs()
	}
}

func (s *State) choose(kind, id, title string) {
	if s.closed.Load() {
		return
	}
	if s.OnOpenSurface != nil {
		s.OnOpenSurface()
	}
	for i, t := range s.tabs {
		if t.kind == kind && t.id == id {
			s.selectTab(i)
			if (kind == "session" || kind == "requests") && s.OnSessionVisible != nil {
				s.OnSessionVisible(id)
			}
			return
		}
	}
	s.tabs = append(s.tabs, surface{kind, id, title})
	s.quietTabs(func() { s.selectTab(len(s.tabs) - 1) })
	s.refreshTabs()
	if (kind == "session" || kind == "requests") && s.OnSessionVisible != nil {
		s.OnSessionVisible(id)
	}
}

func (s *State) selectTab(index int) {
	if index < 0 || index >= len(s.tabs) {
		return
	}
	changed := index != s.active
	s.cancelLink()
	if index != s.active && s.active >= 0 && s.active < len(s.tabs) {
		if current := s.tabs[s.active]; current.kind == "file" {
			if d := s.documents[current.id]; d != nil {
				d.reloadOpen.Set(false)
				d.focus = false
			}
		}
	}
	s.active = index
	s.revealTab = true
	s.tabSelection.Set(index)
	t := s.tabs[index]
	for id, b := range s.browsers {
		if t.kind != "browser" || t.id != id {
			b.hideControls()
		} else {
			b.requestBodyFocus()
		}
	}
	if t.kind == "terminal" {
		if v := s.terminals[t.id]; v != nil {
			v.focusBody = true
		}
	}
	if changed {
		s.tabsChanged()
	}
}

func (s *State) OpenFile(id string) {
	s.openFile(id, nil, false)
}

func (s *State) openFile(id string, navigation *fileNavigation, restoring bool) {
	if s.closed.Load() {
		return
	}
	s.cancelLink()
	for _, f := range s.snapshot.Files {
		if f.ID == id && f.Kind != "directory" {
			if filepreview.Builtin(f.Name) || f.Kind == contracts.FilePreview {
				if restoring {
					return
				}
				s.openUnrenderedFile(f, s.openPreviewFile)
				return
			}
			if f.Kind == contracts.FileExternal || filepreview.External(f.Name, nil) {
				if restoring {
					return
				}
				s.openUnrenderedFile(f, s.openExternalFile)
				return
			}
			request := !f.Loaded && s.documents[id] == nil
			s.recentFiles = append([]string{id}, slices.DeleteFunc(s.recentFiles, func(previous string) bool { return previous == id })...)
			s.openDocument(f, s.scopeID, "", false)
			d := s.documents[id]
			d.navigation = navigation
			if restoring {
				if !s.HoldsTab("file", id) {
					s.tabs = append(s.tabs, surface{"file", id, f.Name})
					s.refreshTabs()
				}
			} else {
				d.focus = true
				s.choose("file", id, f.Name)
			}
			if request {
				s.requestFileRead(d)
			} else if !d.loading {
				s.applyNavigation(d)
			}
			return
		}
	}
	if restoring {
		for _, project := range s.snapshot.Projects {
			relative, ok := strings.CutPrefix(id, project.ID+":")
			if !ok || relative == "" || project.FilesState != contracts.LoadLoading || s.HoldsTab("file", id) {
				continue
			}
			f := contracts.File{ID: id, ProjectID: project.ID, Path: relative, Name: path.Base(relative)}
			s.openDocument(f, s.scopeID, "", false)
			s.documents[id].waitingIndex = true
			s.tabs = append(s.tabs, surface{"file", id, f.Name})
			s.refreshTabs()
			return
		}
	}
}

// openUnrenderedFile opens a project file this workspace cannot show as text.
// The current conversation resolves its path; without one, project root does.
func (s *State) openUnrenderedFile(f contracts.File, open func(string, contracts.LinkedFileResult) error) {
	if s.scopeID != "" {
		if err := s.OpenLink(s.scopeID, f.Path); err != nil {
			s.reportLinkError(err)
		}
		return
	}
	root, err := s.projectRoot(contracts.Session{ProjectID: f.ProjectID})
	if err == nil {
		var absolute string
		absolute, _, _, err = linktarget.ResolveFile(f.Path, root)
		if err == nil {
			err = open("", contracts.LinkedFileResult{File: f, AbsolutePath: absolute})
		}
	}
	if err != nil {
		s.Error = err.Error()
	}
}

func (s *State) OpenChange(id string) {
	if s.closed.Load() {
		return
	}
	if ch := s.fileChange(id); s.changeDiff(ch) != nil {
		s.choose("diff", id, path.Base(ch.Path))
	}
}

func (s *State) OpenRequests(sessionID string) {
	if sessionID != "" && s.RenderRequests != nil {
		s.choose("requests", sessionID, "Requests")
	}
}

func (s *State) OpenSessionAgents(sessionID string) {
	if sessionID != "" && s.RenderSessionAgents != nil {
		s.choose("session-agents", sessionID, "Agents")
	}
}

// OpenSession opens a native side transcript when its renderer is available.
// Hosts without a side renderer keep their existing central navigation.
func (s *State) OpenSession(id string) {
	if s.closed.Load() || id == "" {
		return
	}
	if s.RenderSession == nil {
		if s.OnOpenSession != nil {
			s.OnOpenSession(id)
		}
		return
	}
	title := "Conversation"
	for _, session := range s.snapshot.Sessions {
		if session.ID == id {
			title = session.Title
			break
		}
	}
	s.choose("session", id, title)
}

func (s *State) OpenSurface(kind string) {
	if s.closed.Load() {
		return
	}
	s.Error = ""
	switch kind {
	case "requests":
		s.OpenRequests(s.scopeID)
	case "sidechat":
		if s.canNewSideChat() {
			s.OnNewSideChat()
		}
	case "browser":
		s.openBrowser("", "")
	case "host-browser":
		s.reportLinkError(s.OpenHostBrowser(s.scopeID, ""))
	case "terminal":
		for _, t := range s.snapshot.Terminals {
			if s.terminalInScope(t) {
				s.openTerminal(t)
				return
			}
		}
		s.NewTerminal()
	case "history":
		s.choose(kind, "history", "History")
		s.refreshGitHistory(true)
	case "changes":
		s.choose(kind, "changes", "Changes")
	case "files":
		s.RefreshFiles()
		s.choose("files", "files", "Files")
	default:
		s.choose("picker", "picker", "Workspace")
	}
}

// fileDragHeld reports a file row's drag starting or ending to the host. Both
// file drag sources - the explorer tree and the search results - hand it to
// Element.OnDragging, so a host can step its shell seam handles aside while a
// file or directory travels over them.
func (s *State) fileDragHeld(held bool) {
	if s.OnFileDrag != nil {
		s.OnFileDrag(held)
	}
}

// tabDragHeld reports a tab chip's drag starting or ending to the host.
func (s *State) tabDragHeld(held bool) {
	if s.OnTabDrag != nil {
		s.OnTabDrag(held)
	}
}

// viewKey names a keyed part of the view, so two workspaces on screen at once
// never carry the same key.
func (s *State) viewKey(prefix string) string {
	if s.Host == "" {
		return prefix + s.scopeID
	}
	return prefix + s.Host + ":" + s.scopeID
}

func (s *State) terminalInScope(t contracts.Terminal) bool {
	return t.Status == "running" && t.SessionID == s.scopeID && t.ProjectID == s.ProjectID
}

func (s *State) NewTerminal() {
	if s.closed.Load() {
		return
	}
	s.pendingTerminal = true
	s.command(contracts.CreateTerminal{ProjectID: s.ProjectID, SessionID: s.scopeID})
}

// VisibleSessionIDs returns the conversation IDs whose details may be rendered
// by this workspace. The current workspace scope is included even when no
// session tab is open, followed by the open conversation tabs.
func (s *State) VisibleSessionIDs() []string {
	if s.closed.Load() {
		return nil
	}
	ids := make([]string, 0, 1+len(s.tabs))
	if s.scopeID != "" {
		ids = append(ids, s.scopeID)
	}
	for _, tab := range s.tabs {
		if (tab.kind == "session" || tab.kind == "requests") && tab.id != "" && !slices.Contains(ids, tab.id) {
			ids = append(ids, tab.id)
		}
	}
	return ids
}

func (s *State) ActiveKind() string {
	if len(s.tabs) == 0 {
		return "picker"
	}
	return s.tabs[s.active].kind
}
func (s *State) TabCount() int { return len(s.tabs) }

func (s *State) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	s.saveBrowsers()
	for id, scope := range s.scopes {
		if id != s.scopeID && scope.loadedBrowsers != nil {
			s.saveBrowserTabs(*scope.loadedBrowsers, scope.tabs, scope.active)
		}
	}
	s.cancel()
	s.cancelLink()
	for _, b := range s.browsers {
		b.close()
	}
	for _, t := range s.terminals {
		t.close()
	}
	for _, d := range s.documents {
		if d.autosave != nil {
			d.autosave.Stop()
		}
	}
	for _, scope := range s.scopes {
		for _, document := range scope.documents {
			if document.autosave != nil {
				document.autosave.Stop()
			}
		}
	}
	return s.BrowserSessions.Flush()
}

func (s *State) removeFile(id string) {
	if s.pendingClose.Peek() == id {
		s.pendingClose.Set("")
	}
	if d := s.documents[id]; d != nil {
		if d.saving != nil {
			d.saving.next = nil
		}
		if d.autosave != nil {
			d.autosave.Stop()
		}
		if d.afterClose != nil {
			defer d.afterClose()
			d.afterClose = nil
		}
	}
	delete(s.documents, id)
	for i, t := range s.tabs {
		if t.kind == "file" && t.id == id {
			s.removeTab(i)
			return
		}
	}
}

func (s *State) CloseActive() {
	if len(s.tabs) > 0 {
		s.closeTab(s.active)
	}
}
func (s *State) closeTab(index int) {
	if index < 0 || index >= len(s.tabs) {
		return
	}
	t := s.tabs[index]
	if t.kind == "session" && s.OnCloseSession != nil {
		s.OnCloseSession(t.id)
	}
	if t.kind == "file" {
		if d := s.documents[t.id]; d != nil && d.modified() {
			d.afterClose = nil
			s.pendingClose.Set(t.id)
			return
		}
		s.removeFile(t.id)
		return
	}
	if t.kind == "browser" {
		if b := s.browsers[t.id]; b != nil {
			if b.pinned {
				return
			}
			s.rememberBrowser(b)
			s.releaseBrowser(b)
		}
	}
	if t.kind == "diff" || t.kind == "reply-diff" {
		delete(s.diffs, t.id)
	}
	if t.kind == "terminal" {
		if v := s.terminals[t.id]; v != nil {
			v.close()
			delete(s.terminals, t.id)
		}
		s.command(contracts.CloseTerminal{ID: t.id})
	}
	s.removeTab(index)
	if (t.kind == "session" || t.kind == "requests") && s.OnSessionHidden != nil {
		s.OnSessionHidden(t.id)
	}
}
func (s *State) removeTab(index int) {
	if index < 0 || index >= len(s.tabs) {
		return
	}
	active := s.active
	if index < active {
		active--
	}
	s.tabs = append(s.tabs[:index], s.tabs[index+1:]...)
	if len(s.tabs) == 0 {
		s.active = 0
		s.tabSelection.Set(0)
		if s.OnCloseSurface != nil {
			s.OnCloseSurface()
		}
	} else {
		s.quietTabs(func() { s.selectTab(min(active, len(s.tabs)-1)) })
	}
	s.refreshTabs()
}

func (s *State) View() { s.view(true) }

// Body draws a workspace whose TabStrip is hosted by the shell titlebar.
func (s *State) Body() { s.view(false) }

func (s *State) view(ownTabs bool) {
	s.syncAppearance()
	p := s.palette()
	container := ui.Column().Key(s.viewKey("workspace:")).Label(tr("Workspace surface")).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.Background(design.PanelBackground(p, s.snapshot.Settings.Appearance.Surface)), style.TextColor(p.Text), style.Font(design.Font(s.snapshot.Settings.Appearance.Font)))
	container.OnShortcut(ui.Cmd|ui.Shift, ui.KeyT, func() { s.ReopenClosedBrowser() })
	dragOver := ui.NewSignal(false)
	container.OnDrop(func(value FileDrag, _ ui.Point) { s.OpenFile(value.ID) }).
		OnDragOver(func(_ FileDrag, over bool) { dragOver.Set(over) })
	container.Children(func() {
		ui.Show(dragOver, func() {
			ui.Box().PassThrough(true).AccessHidden(true).Style(style.Position(style.Absolute),
				style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.BorderWidth(1), style.BorderColor(p.Accent))
		})
		if ownTabs {
			ui.Show(func() bool { s.tabUpdates().Get(); return len(s.tabs) > 0 }, func() { s.TabStrip(nil) })
		}
		if s.Error != "" {
			ui.Text(s.Error).Style(style.TextColor(p.Readable(p.Danger)), style.Padding(8, 12))
		}
		type activeSurface struct {
			scope, kind, id string
			document        *document
		}
		ui.DynamicOn(func() activeSurface {
			s.tabUpdates().Get()
			s.tabSelection.Get()
			if s.active < 0 || s.active >= len(s.tabs) {
				return activeSurface{scope: s.scopeID}
			}
			t := s.tabs[s.active]
			active := activeSurface{scope: s.scopeID, kind: t.kind, id: t.id}
			if d := s.documents[t.id]; t.kind == "file" && d != nil && !d.loading {
				active.document = d
			}
			return active
		}, func(active activeSurface) {
			t := surface{kind: active.kind, id: active.id}
			if s.active >= 0 && s.active < len(s.tabs) {
				t = s.tabs[s.active]
			}
			s.activeSurfaceView(t)
		})
	})
	s.imageDialog()
	s.closeConfirmation()
}

func (s *State) activeSurfaceView(t surface) {
	switch t.kind {
	case "file":
		s.fileView(t.id)
	case "files":
		s.FilesView()
	case "diff":
		ui.DynamicOn(s.changesRevision.Get, func(uint64) { s.diffView(t) })
	case "reply-diff":
		s.diffView(t)
	case "changes":
		s.changesView()
	case "history":
		s.historyView()
	case "browser":
		s.browserView(t.id)
	case "host-browser":
		s.hostBrowserView(t.id)
	case "terminal":
		s.terminalView(t.id)
	case "session":
		if s.RenderSession != nil {
			s.RenderSession(t.id)
		}
	case "requests":
		if s.RenderRequests != nil {
			s.RenderRequests(t.id)
		}
	case "session-agents":
		if s.RenderSessionAgents != nil {
			s.RenderSessionAgents(t.id)
		}
	case "background-tasks":
		if s.RenderBackgroundTasks != nil {
			s.RenderBackgroundTasks(t.id)
		}
	case "background-task":
		if s.RenderBackgroundTask != nil {
			s.RenderBackgroundTask(t.id)
		}
	default:
		s.picker()
	}
}

func (s *State) iconButton(icon, label string, action func()) {
	designsystem.InlineIconButton(tr(label)).OnClick(action).Children(func() {
		ui.Icon(assets.Icon(icon)).Style(style.Width(design.Controls().IconSize), style.Height(design.Controls().IconSize))
	})
}

func (s *State) picker() {
	if s.gitAvailable == nil {
		s.gitAvailable = ui.NewSignal(s.hasGit())
	}
	ui.DynamicOn(s.gitAvailable.Get, s.surfacePicker)
}

func (s *State) surfacePicker(hasGit bool) {
	p := s.palette()
	items := []struct{ kind, title, icon string }{}
	if s.RenderRequests != nil && s.scopeID != "" {
		items = append(items, struct{ kind, title, icon string }{"requests", "Requests", "metrics-database"})
	}
	if s.OnNewSideChat != nil && s.scopeID != "" {
		items = append(items, struct{ kind, title, icon string }{"sidechat", "Side chat", "chat-round-line"})
	}
	items = append(items, struct{ kind, title, icon string }{"browser", "Browser", "globe"})
	if s.CanViewHostBrowser(s.scopeID) {
		items = append(items, struct{ kind, title, icon string }{"host-browser", "Remote browser", "monitor"})
	}
	items = append(items, struct{ kind, title, icon string }{"terminal", "Terminal", "terminal"})
	if hasGit {
		items = append(items, struct{ kind, title, icon string }{"changes", "Changes", "list"}, struct{ kind, title, icon string }{"history", "History", "git-branch"})
	}
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Padding(16), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(280), style.Gap(8)).Children(func() {
			for _, item := range items {
				key := item.kind
				if item.kind == "sidechat" {
					key = "side-chat-launcher"
				}
				b := ui.ButtonBase().Key(key).Label(tr(item.title)).Style(style.Width(style.Fill), style.Height(44), style.Padding(0, 14), style.Radius(10), style.BorderWidth(1), style.BorderColor(p.Border), style.Gap(10), style.Align(style.Center), style.Background(sourceInk(p.Dark, .02))).OnClick(func() { s.OpenSurface(item.kind) })
				if item.kind == "sidechat" {
					b.Disabled(!s.canNewSideChat())
				}
				b.Style(style.Hover(style.Background(sourceInk(p.Dark, .05)), style.BorderColor(p.BorderStrong)))
				b.Children(func() {
					ui.Icon(assets.Icon(item.icon)).Style(style.Width(15), style.Height(15), style.TextColor(p.Muted))
					ui.Text(tr(item.title)).Style(style.FontWeight(500), style.TextColor(p.Text))
				})
			}
		})
	})
}

func (s *State) canNewSideChat() bool {
	return s.OnNewSideChat != nil && s.scopeID != "" && (s.CanNewSideChat == nil || s.CanNewSideChat())
}

func (s *State) hasGit() bool {
	for _, project := range s.snapshot.Projects {
		if project.ID == s.ProjectID && project.GitDetected {
			return true
		}
	}
	return false
}

func sourceInk(dark bool, alpha float32) style.Color {
	if dark {
		return style.RGBA(255, 255, 255, alpha)
	}
	return style.RGBA(0, 0, 0, alpha)
}

func (s *State) FilesView() {
	s.filesView("workspace")
}

// FilesDockView shares conversation data with the workspace explorer, while
// keeping each displayed control's identity, focus and scroll state separate.
func (s *State) FilesDockView() {
	s.filesView("dock")
}

func (s *State) explorerUpdates() *ui.Signal[uint64] {
	if s.explorerRevision == nil {
		s.explorerRevision = ui.NewSignal(uint64(0))
	}
	return s.explorerRevision
}

func (s *State) refreshExplorer() {
	if s.explorerRevision != nil {
		s.explorerRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (s *State) filesView(host string) {
	ui.DynamicOn(func() string {
		s.tabUpdates().Get()
		return s.scopeID
	}, func(string) {
		controls := &s.search.workspace
		if host == "dock" {
			controls = &s.search.dock
		}
		s.fileExplorer(host, controls)
	})
}

func (s *State) fileExplorer(host string, controls *fileExplorerControls) {
	s.syncAppearance()
	p := s.palette()
	query := s.fileSearchQuery()
	focusTree := false
	ui.Column().Key(s.viewKey("files-explorer:")+":"+host).Label(tr("Files explorer")).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.Background(design.PanelBackground(p, s.snapshot.Settings.Appearance.Surface)), style.TextColor(p.Text)).Children(func() {
		ui.Row().Style(style.Height(38), style.Padding(0, 8), style.Gap(4), style.Align(style.Center), style.BorderColor(p.Border), style.Background(p.Shell), style.BorderWidth(1, 0, 1, 0)).Children(func() {
			ui.Row().Style(style.Grow(1), style.Height(24), style.Padding(0, 8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(sourceInk(p.Dark, .035))).Children(func() {
				ui.Icon(assets.Icon("magnifer")).Style(style.Width(12), style.Height(12), style.TextColor(p.Faint))
				input := designsystem.SearchSignalInput(query).Placeholder(tr("Search files")).OnChange(func() {
					s.fileSearch = query.Peek()
					s.refreshFileSearch()
				}).OnSubmit(s.activateFileSearch)
				element := input.Label(tr("Search files"))
				element.OnShortcut(0, ui.KeyEscape, func() {
					focusTree = true
					s.clearFileSearch()
				})
				element.OnShortcut(0, ui.KeyDown, func() { s.moveFileSearch(1, controls) })
				element.OnShortcut(0, ui.KeyUp, func() { s.moveFileSearch(-1, controls) })
			})
			ui.DynamicOn(func() bool {
				s.explorerUpdates().Get()
				return s.snapshot.Settings.Files.ShowHidden
			}, func(showHidden bool) {
				icon, label := "eye-closed", "Show all files (even hidden)"
				if showHidden {
					icon, label = "eye", "Hide hidden and ignored files"
				}
				s.iconButton(icon, label, func() {
					settings := s.snapshot.Settings
					settings.Files.ShowHidden = !settings.Files.ShowHidden
					s.command(contracts.UpdateSettings{Settings: &settings})
				})
			})
		})
		ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Padding(4, 0)).Children(func() {
			ui.DynamicOn(s.explorerUpdates().Get, func(uint64) { s.projectFilesStatus() })
			ui.DynamicOn(func() [2]uint64 {
				return [2]uint64{s.search.changes().Get(), s.explorerUpdates().Get()}
			}, func([2]uint64) {
				if s.fileSearch != "" {
					s.fileSearchResults(host, controls)
					return
				}
				tree := s.fileTree(host, p)
				if focusTree {
					tree.AutoFocus()
					focusTree = false
				}
			})
		}).ContextMenu(func(m *ui.Menu) {
			designsystem.Menu(m)
			if s.sessionFiles.active {
				return
			}
			m.Item(tr("New file…")).OnClick(func() {
				s.requestFileAction("create", "", host)
			})
			m.Item(tr("New folder…")).OnClick(func() {
				s.requestFileAction("mkdir", "", host)
			})
		})
	})
	ui.Show(func() bool { return s.fileActionHost.Get() == host }, s.fileActionDialog)
}

func (s *State) fileTree(host string, p design.Tokens) ui.Element {
	folders := s.folders
	var initial []string
	if id := s.activeFile(); id != "" {
		initial = []string{id}
	}
	chosen := ui.NewSet(initial...)
	roots := s.filesIn("")
	files, children := s.explorerFiles(), s.fileChildrenIndex
	tree := ui.TreeBase(roots, func(node fileNode) string { return node.ID }, func(node fileNode) []fileNode {
		if files[node.index].Kind != "directory" {
			return nil
		}
		if nodes := children[node.ID]; nodes != nil {
			return nodes
		}
		return []fileNode{}
	}, func(node fileNode, item ui.TreeRow) {
		file := files[node.index]
		directory := file.Kind == "directory"
		depth := item.Depth()
		row := item.Element().Label(file.Name).Style(
			style.Direction(style.Horizontal), style.Height(fileSearchRowHeight), style.Width(style.Fill), style.Align(style.Center),
			style.Padding(0, 8, 0, 6+14*float32(depth)), style.FontSize(design.TextSize(design.TextBase)),
			style.TextColor(p.Muted), style.Dynamic(func() style.Attr {
				if chosen.Has(file.ID) {
					return style.Of(style.Background(sourceInk(p.Dark, .08)), style.TextColor(p.Text))
				}
				return style.Hover(style.Background(sourceInk(p.Dark, .055)))
			}),
		).DragLook(designsystem.DragLift()).
			OnDragging(s.fileDragHeld).
			ContextMenu(func(menu *ui.Menu) { s.fileContext(file, menu, host) })
		row.Draw(func(painter *ui.Painter, rect ui.Rect) {
			for level := 0; level < depth; level++ {
				x := rect.X + 15 + 14*float32(level)
				painter.Line(x, rect.Y, x, rect.Y+rect.H, 1, p.Border)
			}
		})
		row.OnClick(func() {
			if ui.Current().Modifiers()&(ui.Cmd|ui.Shift) != 0 {
				return
			}
			if directory {
				item.Toggle()
			} else {
				s.openExplorerFile(file)
			}
		})
		if directory {
			item.Arrow().Style(style.Width(16), style.Height(fileSearchRowHeight), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(func() string {
					if folders.Has(file.ID) {
						return "⌄"
					}
					return "›"
				}).AccessHidden(true)
			})
		} else {
			ui.Box().Style(style.Width(16), style.NoShrink(true))
		}
		ui.Image(func() ui.ImageSource { return sourceFileIcon(file, directory && folders.Has(file.ID), p.Dark) }).
			Style(style.Width(14), style.Height(14), style.Margin(0, 4))
		text := ui.Text(file.Name).Style(style.SingleLine(true))
		if file.Modified {
			text.Style(style.TextColor(p.Readable(p.Warning)))
		}
	})
	tree.Expanded(folders).SelectMany(chosen).RowLabel(func(node fileNode) string { return files[node.index].Name }).
		OnActivate(func(node fileNode) {
			file := files[node.index]
			if file.Kind == "directory" {
				folders.Toggle(file.ID)
			} else {
				s.openExplorerFile(file)
			}
		})
	tree.DragRows(func(rows []int) any {
		selected := make([]contracts.File, 0, len(rows))
		var walk func(string)
		index := 0
		walk = func(parent string) {
			for _, node := range children[parent] {
				if len(selected) == len(rows) {
					return
				}
				file := &files[node.index]
				if index == rows[len(selected)] {
					selected = append(selected, *file)
				}
				index++
				if file.Kind == "directory" && folders.PeekHas(file.ID) {
					walk(file.ID)
				}
			}
		}
		walk("")
		return selectedFiles(selected)
	})
	tree.RowHeight(fileSearchRowHeight)
	tree.Label(tr("Workspace files")).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
	return tree.Element
}

func (s *State) activeFile() string {
	if len(s.tabs) > 0 && s.tabs[s.active].kind == "file" {
		return s.tabs[s.active].id
	}
	return ""
}

func (s *State) fileView(id string) {
	d := s.documents[id]
	if d == nil || d.loading {
		return
	}
	p := s.palette()
	ui.Row().Style(style.Height(34), style.Padding(4, 12), style.Gap(8), style.Align(style.Center), style.BorderColor(p.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text(d.file.Path).Style(style.SingleLine(true), style.TextColor(p.Muted), style.Grow(1))
		ui.Show(func() bool { return d.status().Get().readOnly }, func() {
			ui.Text(tr("Read only")).Style(style.TextColor(p.Faint))
		})
		ui.Show(func() bool {
			return !d.status().Get().readOnly && d.modified()
		}, func() {
			ui.Text(tr("Unsaved")).Style(style.TextColor(p.Muted))
		})
		if d.file.Kind == "image" {
			return
		}
		ui.DynamicOn(d.previewMode().Get, func(preview bool) {
			s.quoteHandle("file-quote:"+id, "Drag selection or file to chat", d.dragContent)
			findLabel := "Find in file"
			if preview {
				findLabel = "Find in source"
			}
			s.iconButton("magnifer", findLabel, func() {
				d.focus = false
				d.setPreview(false)
				d.editor.Run(editor.Find)
			})
			if isMarkdown(d.file.Path) {
				label := "Preview"
				if preview {
					label = "Edit"
				}
				text := tr(label)
				ui.ButtonBase().Label(text).Style(style.Padding(4, 8)).
					OnClick(func() { d.setPreview(!preview) }).Children(func() { ui.Text(text) })
			}
		})
		ui.ButtonBase().Label(tr("Save file")).Disabled(func() bool {
			status := d.status().Get()
			return status.readOnly || status.checking || status.conflict || !d.modified()
		}).Style(style.Padding(4, 8)).OnClick(func() { s.save(id) }).Children(func() { ui.Text(tr("Save")) })
	})
	ui.DynamicOn(d.status().Get, func(status documentStatus) {
		if status.errorText != "" && !status.conflict && !status.deleted {
			ui.Row().Style(style.Padding(8, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
				message := ui.Text(status.errorText).Role(ui.RoleAlert).Label(status.errorText).Style(style.TextColor(p.Readable(p.Danger)), style.Grow(1), style.MinWidth(0), style.MaxLines(3))
				message.TooltipTruncated()
				label := "Read current file"
				if status.checking {
					label = "Reading file…"
				}
				designsystem.TextButton(tr(label), designsystem.ButtonPlain).Style(style.NoShrink(true)).Disabled(status.checking).OnClick(func() { s.checkFileVersion(d) })
			})
		}

		if status.conflict && !status.deleted {
			ui.Row().Style(style.Padding(8, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(tr("This file changed since it was opened.")).Style(style.TextColor(p.Readable(p.Warning)), style.Grow(1), style.MinWidth(0))
				designsystem.TextButton(tr("Reload…"), designsystem.ButtonPlain).Style(style.NoShrink(true)).Disabled(!status.canReload).OnClick(func() { d.reloadOpen.Set(true) })
			})
		}

		if status.deleted {
			ui.Text(tr("This file no longer exists.")).Style(style.TextColor(p.Readable(p.Warning)), style.Padding(8, 12))
		}
	})
	canReload := func() bool { return d.status().Get().canReload }
	ui.Watch(canReload, func(ready, _ bool) {
		if !ready {
			d.reloadOpen.Set(false)
		}
	})
	ui.Show(canReload, func() { s.reloadConfirmation(d) })
	if d.file.Kind == "image" {
		s.imagePreview(d.file)
		return
	}
	ui.DynamicOn(d.previewMode().Get, func(preview bool) { s.fileContent(d, preview) })
}

func (s *State) fileContent(d *document, previewMode bool) {
	c := ui.Current()
	p := s.palette()
	id := d.file.ID
	if previewMode {
		preview := ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Selectable()
		selection := linkui.BeginSelection(preview)
		var cfg linkui.Config
		if s.OnLinkConfig != nil {
			cfg = s.OnLinkConfig(d.sourceSession, d.absolutePath)
			cfg.Selection = selection
			d.markdown.Block = func(document *parser.Document, index int) bool {
				return linkui.Block(document, index, cfg, d.markdown.Theme)
			}
		}
		d.markdown.ShareSelection = true
		d.markdown.CodeBlock = design.MarkdownCodeBlock
		d.markdown.LinkMenu = linkui.MarkdownMenu(cfg)
		d.markdown.OnLink = func(raw string) bool {
			if cfg.Open != nil {
				target, err := linktarget.ParsePreview(raw, d.absolutePath)
				if err != nil {
					s.reportLinkError(err)
					return true
				}
				if target.Kind == linktarget.Mail || target.Kind == linktarget.Web && (cfg.Internal == nil || !cfg.Internal()) {
					if cfg.OpenExternal != nil {
						cfg.OpenExternal(raw)
					}
				} else {
					cfg.Open(raw)
				}
				return true
			}
			if err := s.openPreviewLink(d, raw, c.OpenURL); err != nil {
				s.reportLinkError(err)
			}
			return true
		}
		preview.Children(func() {
			designsystem.ScrollViewport(ui.NewScrollState()).Style(style.Grow(1), style.Width(style.Fill), style.Padding(20)).Children(func() {
				preview := markdown.View(linktarget.NormalizeMarkdown(d.editor.Buffer.String()), &d.markdown)
				ui.Watch(d.anchorRequest().Get, func(request, _ markdownAnchorRequest) {
					if request.anchor != "" {
						preview.ScrollToAnchor(request.anchor)
					}
				})
			})
		})
		selection.Menu(preview)
		return
	}
	d.editor.Font = s.codeFont()
	d.editor.LineHeight = 20.0 / 13.0
	d.editor.ReadOnly = d.file.ReadOnly
	d.editor.LineNumbers = editor.LineNumbersOn
	if !s.snapshot.Settings.Files.LineNumbers {
		d.editor.LineNumbers = editor.LineNumbersOff
	}
	d.editor.SoftWrap = s.snapshot.Settings.Files.WordWrap
	d.editor.Theme = codeTheme(ui.Untrack(c.Theme), p)
	d.editor.OnInput = func(editor.InputEvent) bool { s.scheduleAutosave(id); return false }
	view := editor.View(d.editor).Style(style.Grow(1), style.Width(style.Fill))
	if d.focus {
		view.AutoFocus()
		d.focus = false
	}
	ui.Shortcut(ui.Cmd, ui.KeyS, func() { s.save(id) })
}

func (s *State) scheduleAutosave(id string) {
	d := s.documents[id]
	if s.win == nil || d == nil || d.file.ReadOnly || !s.snapshot.Settings.Files.Autosave {
		return
	}
	if d.autosave != nil {
		d.autosave.Stop()
	}
	delay := time.Duration(max(100, s.snapshot.Settings.Files.AutosaveDelay)) * time.Millisecond
	d.autosave = time.AfterFunc(delay, func() {
		if s.closed.Load() {
			return
		}
		s.win.Update(func() {
			if !s.closed.Load() && s.documents[id] == d && s.snapshot.Settings.Files.Autosave && d.conflict == nil {
				s.save(id)
			}
		})
	})
}

func codeTheme(base *ui.Theme, p design.Tokens) *editor.Theme {
	t := editor.DefaultTheme(base)
	t.Background = p.Background
	t.Text = p.Text
	t.LineNumber = p.Faint
	t.ActiveLineNumber = p.Text
	t.Selection = p.Selection
	t.Cursor = p.Caret
	t.Added = p.DiffAdd
	t.Deleted = p.DiffDelete
	t.Modified = p.Warning
	for _, item := range []struct {
		kind editor.TokenKind
		role string
	}{
		{editor.TokenKeyword, "keyword"}, {editor.TokenType, "type"}, {editor.TokenFunction, "function"}, {editor.TokenVariable, "variable"}, {editor.TokenProperty, "property"}, {editor.TokenConstant, "constant"}, {editor.TokenNumber, "number"}, {editor.TokenString, "string"}, {editor.TokenEscape, "escape"}, {editor.TokenRegexp, "stringSpecial"}, {editor.TokenComment, "comment"}, {editor.TokenOperator, "operator"}, {editor.TokenPunctuation, "punctuation"}, {editor.TokenTag, "tag"}, {editor.TokenAttribute, "attribute"}, {editor.TokenMeta, "macro"}, {editor.TokenInvalid, "invalid"},
	} {
		if color, ok := p.Syntax[item.role]; ok {
			t.Tokens[item.kind].Color = color
		}
	}
	return t
}

func (s *State) imagePreview(f contracts.File) {
	d := s.documents[f.ID]
	if d == nil {
		ui.Text(tr("Unable to open image.")).Style(style.Padding(20))
		return
	}
	if d.imageRevision == nil {
		d.imageRevision = ui.NewSignal(uint64(0))
	}
	ui.DynamicOn(d.imageRevision.Get, func(uint64) { s.documentImagePreview(d) })
}

func (s *State) documentImagePreview(d *document) {
	if d.image == nil {
		message := "Loading file…"
		if d.imageError != "" {
			message = "Unable to open image."
		}
		ui.Text(tr(message)).Style(style.Padding(20))
		return
	}
	d.viewer.View(d.image).ContextMenu(func(m *ui.Menu) {
		designsystem.Menu(m)
		m.Item(tr("Fit to window")).OnClick(func() {
			d.viewer.updateGeometry(func(g *imageGeometry) { g.fit() })
		})
		m.Item(tr("Actual size")).OnClick(func() {
			d.viewer.updateGeometry(func(g *imageGeometry) { g.zoom(1, g.width/2, g.height/2) })
		})
		m.Separator()
		m.Item(tr("Open image")).OnClick(func() {
			s.imageID = d.file.ID
			s.imageViewer = ImageViewport{}
			s.imageOpen.Set(true)
		})
	})
}

func (s *State) checkFileVersion(d *document) {
	d.checkingFile = true
	d.refreshStatus()
	s.commandWithResult(contracts.ChangeFile{Action: contracts.FileOpen, ID: d.file.ID}, func(err error) bool {
		d.checkingFile = false
		if err != nil {
			d.saveError = err.Error()
		}
		d.refreshStatus()
		return true
	})
}

func (s *State) reloadConfirmation(d *document) {
	c := ui.Current()
	p := s.palette()
	size := c.Size()
	title := tr("Reload file?")
	designsystem.Dialog(d.reloadOpen, p, func(panel ui.Element) {
		panel.Label(title).Style(style.Width(func() float32 { return max(0, min(380, size.Get().Width-32)) }),
			style.Padding(20), style.Gap(12))
		ui.Text(title).Style(style.Width(style.Fill), style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(600))
		ui.Textf(tr("Reloading %s will discard your unsaved changes."), d.file.Name).Style(style.Width(style.Fill), style.TextColor(p.Muted))
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Justify(style.End)).Children(func() {
			designsystem.TextButton(tr("Cancel"), designsystem.ButtonPlain).AutoFocus().OnClick(func() { d.reloadOpen.Set(false) })
			designsystem.TextButton(tr("Discard and reload"), designsystem.ButtonPlain).OnClick(func() {
				d.file = *d.conflict
				d.editor.Buffer.Reset(d.file.Content)
				d.conflict, d.closeAfterSave = nil, false
				d.reloadOpen.Set(false)
				d.saveError = ""
				d.focus = true
				d.refreshStatus()
			})
		})
	})

}

func (s *State) closeConfirmation() {
	c := ui.Current()
	p, size := s.palette(), c.Size()
	designsystem.DialogFor(s.pendingClose, p, func(id string, panel ui.Element) {
		d := s.documents[id]
		if d == nil {
			return
		}
		title := fmt.Sprintf(tr("Save changes to %s?"), d.file.Name)
		cancel := func() { d.afterClose = nil; s.pendingClose.Set("") }
		panel.Label(title).Style(style.Width(func() float32 { return max(0, min(400, size.Get().Width-32)) }),
			style.Padding(20), style.Gap(12))
		name := ui.Text(title).Style(style.Width(style.Fill), style.MaxLines(3), style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(600))
		name.TooltipTruncated()
		ui.Text(tr("Your changes will be lost if you close without saving.")).Style(style.Width(style.Fill), style.TextColor(p.Muted))
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Justify(style.End)).Children(func() {
			designsystem.TextButton(tr("Cancel"), designsystem.ButtonPlain).AutoFocus().OnClick(cancel)
			designsystem.TextButton(tr("Don't save"), designsystem.ButtonPlain).OnClick(func() {
				s.pendingClose.Set("")
				s.removeFile(id)
			})
			designsystem.TextButton(tr("Save"), designsystem.ButtonPrimary).Disabled(d.checkingFile || d.file.ReadOnly || d.conflict != nil).OnClick(func() {
				s.pendingClose.Set("")
				if !d.modified() {
					s.removeFile(id)
					return
				}
				d.closeAfterSave = true
				s.save(id)
			})
		})
	})
}

func (s *State) diffView(tab surface) {
	c := ui.Current()
	d := s.diffs[tab.id]
	if tab.kind == "diff" {
		d = s.changeDiff(s.fileChange(tab.id))
	}
	if d == nil {
		ui.Text(tr("Diff unavailable")).Style(style.TextColor(s.palette().Muted), style.Margin(16))
		return
	}
	d.LineSelection = true
	path := tab.title
	if tab.kind == "diff" {
		path = s.fileChange(tab.id).Path
	} else if _, p, ok := strings.Cut(strings.TrimPrefix(tab.id, "reply:"), ":"); ok {
		path = p
	}
	layout := ui.NewSignal(d.Layout)
	ui.Row().Style(style.Height(34), style.Padding(4, 12), style.Align(style.Center), style.Gap(8)).Children(func() {
		ui.Text(tr("Changes")).Style(style.TextColor(s.palette().Muted))
		ui.Spacer()
		s.quoteHandle("diff-quote:"+tab.id, "Drag selected lines or diff to chat", func() any { return diffQuote(path, d) })
		designsystem.TextButton(tr("Unified"), designsystem.ButtonPlain).OnClick(func() { layout.Set(editor.DiffUnified) })
		designsystem.TextButton(tr("Split"), designsystem.ButtonPlain).OnClick(func() { layout.Set(editor.DiffSplit) })
	})
	d.Font = s.codeFont()
	d.Theme = codeTheme(ui.Untrack(c.Theme), s.palette())
	ui.DynamicOn(layout.Get, func(next editor.DiffLayout) {
		d.Layout = next
		editor.DiffView(d).Key("workspace-diff:"+tab.id).Style(style.Grow(1), style.Width(style.Fill)).Label(tr("Change details"))
	})
}

func (s *State) changesView() {
	designsystem.ScrollViewport(ui.NewScrollState()).Style(style.Grow(1), style.Width(style.Fill), style.Padding(16)).Children(func() {
		ui.Text(tr("Changes")).Style(style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(600), style.Margin(0, 0, 16, 0))
		ui.DynamicOn(s.changesRevision.Get, func(uint64) {
			visible := false
			changes := s.groupedChanges()
			for i := range changes {
				ch := &changes[i]
				status := ch.Status()
				if status == "" || (s.ProjectID != "" && ch.ProjectID != s.ProjectID) {
					continue
				}
				visible = true
				s.changeRow(ch, status)
			}
			if !visible {
				ui.Text(tr("No changes")).Style(style.TextColor(s.palette().Muted))
			}
		})
	})
}

func (s *State) changeRow(ch *fileChange, status string) {
	p := s.palette()
	var row ui.Element
	if ch.ContentUnavailable {
		c := design.Controls()
		row = ui.Row().Style(style.Align(style.Center), style.MinHeight(c.ButtonHeight), style.Padding(c.ButtonPaddingY, c.ButtonPaddingX))
	} else {
		row = designsystem.RowButton().OnClick(func() { s.OpenChange(ch.ID) }).
			DragFrom(func() any { return diffQuote(ch.Path, ch.diff()) }).DragLook(designsystem.DragLift()).OnDragging(s.fileDragHeld)
	}
	row.Key(ch.ID).Label(ch.Path).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		ui.Icon(assets.Icon("file-code")).Style(style.Width(16), style.Height(16))
		ui.Text(ch.Path).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).TruncateMiddle().TooltipTruncated()
		switch {
		case ch.ContentUnavailable:
			ui.Text(tr("Diff unavailable")).Style(style.TextColor(p.Muted))
		case status == "added" && ch.NewContent == "":
			ui.Text(tr("Added")).Style(style.TextColor(p.Readable(p.Success)))
		case status == "deleted" && ch.OldContent == "":
			ui.Text(tr("Deleted")).Style(style.TextColor(p.Readable(p.Danger)))
		default:
			added, deleted := ch.stats()
			ui.Textf(tr("+%d"), added).Style(style.TextColor(p.Readable(p.Success)))
			ui.Textf(tr("−%d"), deleted).Style(style.TextColor(p.Readable(p.Danger)))
		}
	})
}

func shortSHA(sha string) string { return sha[:min(7, len(sha))] }
