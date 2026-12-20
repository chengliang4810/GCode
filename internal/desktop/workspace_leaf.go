package desktop

import (
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/linkui"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Terminal and workspace leaves (docs/workspace-split.md sections 3, 5 and 9).
// A leaf of either kind owns its own workbench state: the right-column
// workspace keeps its State, and every leaf gets a State of its own, so two
// leaves never share tabs, the active surface or a scroll position. A terminal
// leaf's State holds exactly the host terminal the leaf names; its process
// belongs to the host, and closing the leaf only detaches the view.

// createLeafWorkspace gives a leaf its own workbench state showing tabs.
func (a *App) createLeafWorkspace(pane worklayout.PaneID, tabs []workbench.TabRef, active int) *workbench.State {
	if a.leafWorkspaces == nil {
		a.leafWorkspaces = map[worklayout.PaneID]*workbench.State{}
	}
	if old := a.leafWorkspaces[pane]; old != nil {
		old.FlushAutosaves()
		_ = old.Close()
	}
	state := a.newWorkspace(pane)
	a.leafWorkspaces[pane] = state
	if len(tabs) > 0 {
		state.Reopen(tabs, active)
	}
	// Reopening a saved leaf must not steal the focus the restore names nor
	// write a layout back while it is being read, so the hooks that activate
	// the leaf and persist its tabs are wired once the restore is done.
	state.OnOpenSurface = func() { a.activatePane(pane) }
	state.OnTabsChanged = func() { a.savePaneLayout() }
	return state
}

func (a *App) mainWorkspace() *workbench.State {
	state := a.newWorkspace("")
	state.OnOpenSurface = func() { a.setPanel(1, true) }
	state.OnCloseSurface = func() { a.setPanel(1, false) }
	state.OnOpenSession = a.selectSession
	state.OnSessionVisible = func(string) { a.refreshSessionSubscription() }
	state.OnSessionHidden = state.OnSessionVisible
	state.RenderSession = a.sideTranscript
	state.RenderBackgroundTasks = a.backgroundTaskDirectoryView
	state.RenderSessionAgents = a.sessionAgentDirectoryView
	state.RenderBackgroundTask = a.backgroundTaskDetailView
	state.OnCloseSession = a.dismissSideComposer
	state.OnNewSideChat = a.newSideChat
	state.CanNewSideChat = a.canNewSideChat
	state.OnToggleExpand = a.toggleWorkspaceExpanded
	state.OnAnnotation = a.attachAnnotation
	return state
}

func (a *App) newWorkspace(pane worklayout.PaneID) *workbench.State {
	state := workbench.New(a.win, a.service)
	state.ProjectID = a.projectID
	state.SetConversation(a.sessionID)
	state.Host = string(pane)
	state.Dispatch = a.dispatchWithResult
	state.OnFileDrag = a.setFileDragActive
	state.OnTabDrag = a.setTabDragActive
	state.OnLinkError = a.showLinkError
	state.OnOpenExternalFile = a.openExternalWorkspaceFile
	state.OnOpenFilePreview = func(sessionID string, result contracts.LinkedFileResult) {
		a.openPreviewFileWith(sessionID, result, state.OpenFilePreview)
	}
	state.OnLinkConfig = func(sessionID, documentPath string) linkui.Config {
		return a.linkConfig(sessionID, documentPath, a.openURL)
	}
	state.OnForeignTabDrop = a.dropForeignWorkspaceTab
	state.OnTerminalOpen = func(terminal string) bool { return a.claimTerminal(state, pane, terminal) }
	state.Update(a.state)
	return state
}

// releaseLeafWorkspace drops one leaf's workbench state: its views let go of
// what they subscribed to, and the host's terminals keep running (section 9).
// The edits its autosave timer has not written yet are handed to the host
// first: closing the state only stops the timer (section 9).
func (a *App) releaseLeafWorkspace(pane worklayout.PaneID) {
	if state := a.leafWorkspaces[pane]; state != nil {
		state.FlushAutosaves()
		_ = state.Close()
		delete(a.leafWorkspaces, pane)
	}
}

// closeLeafWorkspaces releases every leaf's workbench state when the window
// closes.
func (a *App) closeLeafWorkspaces() {
	for pane := range a.leafWorkspaces {
		a.releaseLeafWorkspace(pane)
	}
	a.leafWorkspaces = nil
}

// rebuildLeafWorkspaces gives every terminal and workspace leaf a fresh state
// on the attached window, keeping the tabs it showed: a restored layout opens
// its terminals once the window can render them.
func (a *App) rebuildLeafWorkspaces() {
	type held struct {
		tabs   []workbench.TabRef
		active int
	}
	saved := map[worklayout.PaneID]held{}
	for pane, state := range a.leafWorkspaces {
		tabs, active := state.Tabs()
		saved[pane] = held{tabs: tabs, active: active}
	}
	a.closeLeafWorkspaces()
	if a.panes == nil {
		return
	}
	for _, leaf := range worklayout.Leaves(a.panes.tree) {
		if leaf.Kind == worklayout.PaneKindSession {
			continue
		}
		tabs, active := a.leafTabsOf(leaf), 0
		if leaf.Kind == worklayout.PaneKindWorkspace {
			if kept, ok := saved[leaf.ID]; ok {
				tabs, active = kept.tabs, kept.active
			}
		}
		a.createLeafWorkspace(leaf.ID, tabs, active)
	}
}

// leafTabsOf is what a leaf carries without a state of its own: a terminal leaf
// names its host terminal.
func (a *App) leafTabsOf(leaf worklayout.Leaf) []workbench.TabRef {
	if leaf.Kind != worklayout.PaneKindTerminal {
		return nil
	}
	terminal := a.paneRegion().terminals[leaf.ID]
	if terminal == "" {
		return nil
	}
	return []workbench.TabRef{{Kind: "terminal", ID: terminal}}
}

// workspaceLeafTabs is what a workspace leaf persists: the surfaces its own
// workbench holds and the one it shows.
func (a *App) workspaceLeafTabs(pane worklayout.PaneID) paneWorkspace {
	state := a.leafWorkspaces[pane]
	if state == nil {
		return paneWorkspace{}
	}
	tabs, active := state.Tabs()
	return paneWorkspace{tabs: tabs, active: active}
}

// paneWorkspaces collects the tabs of every workspace leaf in the region.
func (a *App) paneWorkspaces() map[worklayout.PaneID]paneWorkspace {
	workspaces := map[worklayout.PaneID]paneWorkspace{}
	for _, leaf := range worklayout.Leaves(a.paneRegion().tree) {
		if leaf.Kind == worklayout.PaneKindWorkspace {
			workspaces[leaf.ID] = a.workspaceLeafTabs(leaf.ID)
		}
	}
	return workspaces
}

// replaceLeafWorkspaces rebuilds every terminal and workspace leaf's state for
// the region that was just opened (a project load): a leaf ID belongs to one
// project's layout, so a leaf the layout names never inherits another
// project's tabs by sharing its pane ID (section 9). It reports whether any
// leaf state existed before or after, so the view is remade when a surface
// changed owner.
func (a *App) replaceLeafWorkspaces(workspaces map[worklayout.PaneID]paneWorkspace) bool {
	had := len(a.leafWorkspaces) > 0
	a.closeLeafWorkspaces()
	region := a.paneRegion()
	for _, leaf := range worklayout.Leaves(region.tree) {
		switch leaf.Kind {
		case worklayout.PaneKindSession:
			continue
		case worklayout.PaneKindTerminal:
			a.createLeafWorkspace(leaf.ID, a.leafTabsOf(leaf), 0)
		default:
			saved := workspaces[leaf.ID]
			a.createLeafWorkspace(leaf.ID, saved.tabs, saved.active)
		}
	}
	return had || len(a.leafWorkspaces) > 0
}

// reconcileLeafWorkspaces lines the leaf states up with the region that was
// just installed by an undo: a leaf that is still there keeps its own state, a
// restored leaf takes the tabs its snapshot saved, and a leaf the region no
// longer holds releases its state (section 9).
func (a *App) reconcileLeafWorkspaces(workspaces map[worklayout.PaneID]paneWorkspace) {
	region := a.paneRegion()
	kept := map[worklayout.PaneID]*workbench.State{}
	for _, leaf := range worklayout.Leaves(region.tree) {
		if state := a.leafWorkspaces[leaf.ID]; state != nil && leaf.Kind != worklayout.PaneKindSession {
			kept[leaf.ID] = state
			delete(a.leafWorkspaces, leaf.ID)
		}
	}
	for pane := range a.leafWorkspaces {
		a.releaseLeafWorkspace(pane)
	}
	a.leafWorkspaces = kept
	for _, leaf := range worklayout.Leaves(region.tree) {
		if leaf.Kind == worklayout.PaneKindSession || a.leafWorkspaces[leaf.ID] != nil {
			continue
		}
		if leaf.Kind == worklayout.PaneKindTerminal {
			a.createLeafWorkspace(leaf.ID, a.leafTabsOf(leaf), 0)
			continue
		}
		saved := workspaces[leaf.ID]
		a.createLeafWorkspace(leaf.ID, saved.tabs, saved.active)
	}
}

// updateLeafWorkspaces brings every leaf's workbench state up to date with a
// snapshot the right-column workspace already took.
func (a *App) updateLeafWorkspaces(snapshot contracts.Snapshot) {
	for _, state := range a.leafWorkspaces {
		state.Update(snapshot)
	}
}

// updateLeafTranscripts is the message-only projection for leaf states.
func (a *App) updateLeafTranscripts(snapshot contracts.Snapshot) {
	for _, state := range a.leafWorkspaces {
		state.UpdateTranscript(snapshot)
	}
}

// syncLeafWorkspaces points every leaf's workbench at the project and
// conversation requests are attributed to (section 9); its surfaces stay the
// leaf's own.
func (a *App) syncLeafWorkspaces() {
	for _, state := range a.leafWorkspaces {
		state.ProjectID = a.projectID
		state.SetConversation(a.sessionID)
	}
}

// measureTerminalCell measures one terminal cell from the mono font the
// terminals use, cached per font: a terminal leaf must keep 60 columns (section
// 3), and how wide a column is depends on that font. Before any view has
// measured it the width stays 0 and the terminal's own minimum width applies.
func (a *App) measureTerminalCell() {
	c := ui.Current()
	appearance := a.state.Settings.Appearance
	font := design.MonoFont(appearance.TerminalFont)
	if font == "" {
		font = "Geist Mono"
	}
	size := float32(appearance.TerminalFontSize)
	if size <= 0 {
		size = 13
	}
	key := font + ":" + strconv.FormatFloat(float64(size), 'g', -1, 32)
	if key == a.terminalCellKey {
		return
	}
	width := float64(c.ShapeText("MMMMMMMMMM", s.Of(s.Font(font), s.FontSize(size)), 0).Width) / 10
	a.terminalCellKey, a.terminalCellWidth = key, width
}

// nextLeafID is the first pane ID with prefix that the tree does not hold yet.
func nextLeafID(tree worklayout.Tree, prefix string) worklayout.PaneID {
	next := 1
	for _, leaf := range worklayout.Leaves(tree) {
		index, ok := strings.CutPrefix(string(leaf.ID), prefix)
		if !ok {
			continue
		}
		if number, err := strconv.Atoi(index); err == nil && number >= next {
			next = number + 1
		}
	}
	return worklayout.PaneID(prefix + strconv.Itoa(next))
}

// terminalByID finds one host terminal of the published snapshot.
func (a *App) terminalByID(id string) (contracts.Terminal, bool) {
	if id == "" {
		return contracts.Terminal{}, false
	}
	for _, terminal := range a.state.Terminals {
		if terminal.ID == id {
			return terminal, true
		}
	}
	return contracts.Terminal{}, false
}

// paneTerminalLeaf reports the terminal leaf showing terminal, if any: one
// terminal lives in at most one terminal leaf (section 1).
func (a *App) paneTerminalLeaf(terminal string) (worklayout.PaneID, bool) {
	if a.panes == nil || terminal == "" {
		return "", false
	}
	for pane, shown := range a.panes.terminals {
		if shown == terminal {
			return pane, true
		}
	}
	return "", false
}

// terminalTitle names a terminal leaf: its terminal's title, or the missing
// marker when the host no longer holds it.
func (a *App) terminalTitle(terminal string) string {
	if meta, ok := a.terminalByID(terminal); ok {
		if meta.Title != "" {
			return meta.Title
		}
		return tr("Terminal")
	}
	return tr("Missing terminal")
}

// terminalSplitFits reports whether dropping a terminal on side would fit: the
// terminal's leaf, or the leaf already showing it (which the gesture moves),
// has to sit beside the target at both kinds' minimums.
func (a *App) terminalSplitFits(terminal string, target worklayout.PaneID, side worklayout.Side) bool {
	region := a.paneRegion()
	if _, ok := a.terminalByID(terminal); !ok {
		return false
	}
	tree := region.tree
	if existing, ok := a.paneTerminalLeaf(terminal); ok {
		if existing == target {
			return false
		}
		tree = worklayout.Close(tree, existing)
	}
	_, ok := a.paneSplit(tree, target, side, worklayout.Leaf{Kind: worklayout.PaneKindTerminal, ID: probePaneID})
	return ok
}

// detachTabFromWorkspaces removes one surface from whichever workbench holds it
// (the right-column workspace or a leaf), the way pulling the surface out into
// its own leaf does. The terminal process is never ended by this.
func (a *App) detachTabFromWorkspaces(kind, id string) {
	if a.workspace != nil && a.workspace.DetachTab(kind, id) {
		return
	}
	for _, state := range a.leafWorkspaces {
		if state.DetachTab(kind, id) {
			return
		}
	}
}

// openTerminalPane puts the terminal in a terminal leaf beside target (section
// 3): a new leaf, or the leaf already showing that terminal moved beside the
// target, so one terminal never sits in two terminal leaves.
func (a *App) openTerminalPane(target worklayout.PaneID, side worklayout.Side, terminal string) (worklayout.PaneID, bool) {
	region := a.paneRegion()
	if _, ok := a.terminalByID(terminal); !ok {
		return "", false
	}
	if existing, ok := a.paneTerminalLeaf(terminal); ok {
		if existing == target {
			return existing, false
		}
		if !a.movePane(existing, target, side) {
			return existing, false
		}
		a.activatePane(existing)
		return existing, true
	}
	id := nextLeafID(region.tree, "terminal-")
	tree, ok := a.paneSplit(region.tree, target, side, worklayout.Leaf{Kind: worklayout.PaneKindTerminal, ID: id})
	if !ok {
		return "", false
	}
	a.rememberPaneLayout(region.tree)
	region.tree = tree
	region.terminals[id] = terminal
	// The terminal leaves the workspace tab it was dragged out of: one terminal,
	// one leaf. Its process keeps running in the host.
	a.detachTabFromWorkspaces("terminal", terminal)
	a.createLeafWorkspace(id, []workbench.TabRef{{Kind: "terminal", ID: terminal}}, 0)
	region.active = id
	a.commitPaneStructure()
	return id, true
}

// openWorkspacePane puts a workspace leaf beside target (section 3), showing
// the surface that was dragged (empty for a fresh workspace leaf).
func (a *App) openWorkspacePane(target worklayout.PaneID, side worklayout.Side, tab workbench.TabRef) (worklayout.PaneID, bool) {
	return a.openWorkspacePaneFrom(target, side, tab, "")
}

// openWorkspacePaneFrom puts a workspace leaf beside target and moves the
// dragged surface out of the workspace named by host ("" is the right-column
// workspace) into the new leaf: a pulled-out tab leaves its old tab list,
// taking an open file document and its unsaved edits with it (section 7).
// A surface the source cannot hand over, or a snapshot cannot reopen, refuses
// the whole drop: the new leaf is dropped before it reaches the tree, the
// focus and the shell's panels stay where they were, nothing is saved and no
// undo step is pushed.
func (a *App) openWorkspacePaneFrom(target worklayout.PaneID, side worklayout.Side, tab workbench.TabRef, host string) (worklayout.PaneID, bool) {
	region := a.paneRegion()
	id := nextLeafID(region.tree, "workspace-")
	tree, ok := a.paneSplit(region.tree, target, side, worklayout.Leaf{Kind: worklayout.PaneKindWorkspace, ID: id})
	if !ok {
		return "", false
	}
	// The snapshot is captured before the surface moves, so undo has the tab
	// and the layout as they were, and pushed only once the leaf took it.
	snapshot, ok := a.paneLayoutSnapshotOf(region.tree)
	if !ok {
		return "", false
	}
	// Resolving a terminal another workspace or leaf already shows focuses
	// that holder or opens the right panel (claimTerminal): a refused drop
	// puts the panels and the focus back, so rolling the new leaf back leaves
	// no trace of the attempt.
	panels := a.capturePaneShellPanels()
	source := a.workspaceHolding(host, tab)
	opened := true
	a.quietPaneSaves(func() {
		if tab.Kind == "" || source == nil {
			var tabs []workbench.TabRef
			if tab.Kind != "" {
				tabs = append(tabs, tab)
			}
			state := a.createLeafWorkspace(id, tabs, 0)
			// A surface the snapshot cannot reopen opens nothing, so the leaf
			// is refused rather than left empty.
			opened = tab.Kind == "" || state.HoldsTab(tab.Kind, tab.ID)
			return
		}
		state := a.createLeafWorkspace(id, nil, 0)
		// A surface the source cannot hand over stays with the source: a kind
		// the snapshot cannot reopen has no fallback to open from, a file the
		// destination already has open is refused rather than overwritten, and
		// a terminal the destination refuses stays where it is (TransferTab), so
		// the new leaf never opens a second copy of a document (section 9).
		// TransferTab reports the tab the leaf actually holds: a moved browser
		// tab keeps its own ID, and a file preview already open there hands
		// back that tab, so the leaf counts as opened only when it really
		// holds the tab.
		moved, ok := source.TransferTab(state, tab.Kind, tab.ID)
		opened = ok && state.HoldsTab(moved.Kind, moved.ID)
	})
	if !opened {
		a.releaseLeafWorkspace(id)
		region.active = snapshot.active
		a.restorePaneShellPanels(panels)
		a.markPaneLayout()
		// A refused pull-out keeps the surface where it is; the light toast
		// tells the user the drop did nothing instead of vanishing silently.
		a.notification(toastWarning, "This tab cannot be moved here")
		return "", false
	}
	a.pushPaneLayout(snapshot)
	region.tree = tree
	region.active = id
	a.commitPaneStructure()
	return id, true
}

// paneShellPanels is the shell's panel state a refused drop puts back: opening
// a surface can resolve a terminal another workspace already shows, which
// focuses that holder or opens the right panel, and a drop that is rolled back
// must leave the panels as the user had them (section 9).
type paneShellPanels struct {
	sidebar, right, files bool
	rightExpanded         bool
	opened                [3]uint64
	motion                [3]bool
}

// capturePaneShellPanels records the panels before a change that can be rolled
// back.
func (a *App) capturePaneShellPanels() paneShellPanels {
	return paneShellPanels{
		sidebar: a.sidebar, right: a.right, files: a.files,
		rightExpanded: a.rightExpanded, opened: a.panelOpened, motion: a.panelMotion,
	}
}

// restorePaneShellPanels puts back the panels a rolled-back change opened or
// focused.
func (a *App) restorePaneShellPanels(panels paneShellPanels) {
	if a.sidebar == panels.sidebar && a.right == panels.right && a.files == panels.files &&
		a.rightExpanded == panels.rightExpanded && a.panelOpened == panels.opened && a.panelMotion == panels.motion {
		return
	}
	a.sidebar, a.right, a.files, a.rightExpanded = panels.sidebar, panels.right, panels.files, panels.rightExpanded
	a.panelOpened, a.panelMotion = panels.opened, panels.motion
	if a.workspaceExpanded != nil {
		a.workspaceExpanded.Set(panels.rightExpanded)
	}
	a.refreshPanelLayout()
}

// workspaceHolding finds the workspace state that holds tab, preferring the
// host the drag named; an unnamed host starts at the right-column workspace.
func (a *App) workspaceHolding(host string, tab workbench.TabRef) *workbench.State {
	if tab.Kind == "" {
		return nil
	}
	if host != "" {
		if state := a.leafWorkspaces[worklayout.PaneID(host)]; state != nil && state.HoldsTab(tab.Kind, tab.ID) {
			return state
		}
	}
	if a.workspace != nil && a.workspace.HoldsTab(tab.Kind, tab.ID) {
		return a.workspace
	}
	for _, state := range a.leafWorkspaces {
		if state.HoldsTab(tab.Kind, tab.ID) {
			return state
		}
	}
	return nil
}

// quietPaneSaves runs fn without writing the layout; the rearrangement that
// calls it commits its finished tree once.
func (a *App) quietPaneSaves(fn func()) {
	a.paneSaveQuiet++
	defer func() { a.paneSaveQuiet-- }()
	fn()
}

// claimTerminal makes one terminal appear in at most one view (section 9): a
// workspace that would open a terminal already shown elsewhere leaves the view
// where it is and focuses the leaf or workspace that holds it, refusing the
// duplicate.
func (a *App) claimTerminal(origin *workbench.State, originPane worklayout.PaneID, terminal string) bool {
	if terminal == "" {
		return false
	}
	var tree worklayout.Tree
	if a.panes != nil {
		tree = a.panes.tree
	}
	for pane, state := range a.leafWorkspaces {
		if pane == originPane || state == origin || state == nil || !state.ShowsTerminal(terminal) {
			continue
		}
		// Undo installs the restored tree before it hands dragged-out tabs
		// back (restoreWorkspaceTabs), so a leaf state the restored tree no
		// longer holds is still in a.leafWorkspaces until
		// reconcileLeafWorkspaces releases it. That state is on its way out
		// and must not keep the terminal claimed: the tab is travelling back
		// to the workspace or restored leaf that owned it.
		if tree != nil {
			if _, live := leafOf(tree, pane); !live {
				continue
			}
		}
		a.activatePane(pane)
		return false
	}
	if a.workspace != nil && a.workspace != origin && a.workspace.ShowsTerminal(terminal) {
		a.setPanel(1, true)
		return false
	}
	if pane, ok := a.paneTerminalLeaf(terminal); ok && pane != originPane {
		a.activatePane(pane)
		return false
	}
	return true
}

// workspaceLeafTitle names a workspace leaf after the surface its own workbench
// shows.
func (a *App) workspaceLeafTitle(pane worklayout.PaneID) string {
	if state := a.leafWorkspaces[pane]; state != nil {
		return state.ActiveTitle()
	}
	return tr("Workspace")
}

// paneLeafTitle names any leaf after what it carries, for its header's controls.
func (a *App) paneLeafTitle(leaf worklayout.Leaf) string {
	switch leaf.Kind {
	case worklayout.PaneKindTerminal:
		return a.terminalTitle(a.paneRegion().terminals[leaf.ID])
	case worklayout.PaneKindWorkspace:
		return a.workspaceLeafTitle(leaf.ID)
	default:
		return a.paneTitle(a.sessionOfLeaf(leaf.ID), true)
	}
}

// paneKindGripLabel and paneKindCloseLabel name a leaf's controls after the kind
// of leaf they act on, so assistive technology reads which pane they belong to.
func paneKindGripLabel(kind worklayout.PaneKind, title string) string {
	switch kind {
	case worklayout.PaneKindTerminal:
		return tr("Move terminal") + " " + title
	case worklayout.PaneKindWorkspace:
		return tr("Move workspace") + " " + title
	}
	return paneGripLabel(title)
}

func paneKindCloseLabel(kind worklayout.PaneKind, title string) string {
	switch kind {
	case worklayout.PaneKindTerminal:
		return tr("Close terminal") + " " + title
	case worklayout.PaneKindWorkspace:
		return tr("Close workspace") + " " + title
	}
	return paneCloseLabel(title)
}

// terminalLeafState is the comparable part of one terminal leaf: the terminal's
// name and activity, and whether the host still holds it.
type terminalLeafState struct {
	title   string
	status  contracts.SessionStatus
	present bool
}

// terminalLeafStateOf reads one terminal leaf's header state.
func (a *App) terminalLeafStateOf(pane worklayout.PaneID) terminalLeafState {
	id := a.paneRegion().terminals[pane]
	state := a.leafWorkspaces[pane]
	terminal, found := a.terminalByID(id)
	present := found && state != nil && state.TabCount() > 0
	status := contracts.Idle
	if terminal.Status == "running" {
		status = contracts.Working
	}
	// The selector reads values only: localising the missing name would need a
	// window context, which a signal flush outside a frame does not have.
	return terminalLeafState{title: terminal.Title, status: status, present: present}
}

// terminalPaneLeaf places one terminal leaf: its header, then the terminal
// surface its own workbench renders. The leaf shows its terminal whether or not
// it holds the focus; a terminal that ended leaves a placeholder with the close
// control that takes the leaf out (section 9).
func (a *App) terminalPaneLeaf(leaf worklayout.Leaf, rects, dropRects func() map[worklayout.PaneID]worklayout.Rect, origin float32) {
	id := leaf.ID
	_, content, _ := a.paneLeafBox("pane-leaf:", leaf, rects, dropRects, origin)
	content.Children(func() {
		ui.DynamicOn(func() terminalLeafState {
			a.paneSessionUpdates().Get()
			return a.terminalLeafStateOf(id)
		}, func(state terminalLeafState) {
			title := state.title
			if !state.present {
				title = tr("Missing terminal")
			} else if title == "" {
				title = tr("Terminal")
			}
			a.terminalPaneHeader(leaf, title, state.status, state.present)
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				if !state.present {
					a.terminalPaneGone(leaf, title)
					return
				}
				if workbench := a.leafWorkspaces[id]; workbench != nil {
					workbench.Body()
				}
			})
		})
	})
}

// terminalPaneHeader draws a terminal leaf's header (section 5): its activity
// glyph, the terminal's name, its close control and its drag grip.
func (a *App) terminalPaneHeader(leaf worklayout.Leaf, title string, status contracts.SessionStatus, present bool) {
	hovered := ui.NewSignal(false)
	row := ui.Row().Key("pane-header:"+string(leaf.ID)).Style(
		s.Height(design.WorkspacePaneHeaderHeight), s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true),
		s.Padding(0, design.WorkspacePaneHeaderPadding), s.Gap(6), s.Align(s.Center),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		if present {
			a.sidebarStatusGlyph(contracts.Session{ID: string(leaf.ID), Title: title, Status: status})
		}
		a.paneLeafTitleButton(leaf, title)
		a.paneActiveMark(leaf)
		close := inlineIconButton("close", paneKindCloseLabel(leaf.Kind, title)).Style(s.NoShrink(true)).OnClick(func() { a.closePane(leaf.ID) })
		close.Key("pane-close:" + string(leaf.ID))
		a.paneGrip(leaf, hovered)
	})
}

// workspacePaneLeaf places one workspace leaf: its header, then the workbench
// the leaf owns (its tab strip and the active surface).
func (a *App) workspacePaneLeaf(leaf worklayout.Leaf, rects, dropRects func() map[worklayout.PaneID]worklayout.Rect, origin float32) {
	id := leaf.ID
	_, content, _ := a.paneLeafBox("pane-leaf:", leaf, rects, dropRects, origin)
	content.Children(func() {
		a.workspacePaneHeader(leaf)
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			if state := a.leafWorkspaces[id]; state != nil {
				state.View()
			}
		})
	})
}

// workspacePaneHeader draws a workspace leaf's header (section 5): the surface
// its workbench shows, its close control and its drag grip. The title follows
// the leaf's own tab strip.
func (a *App) workspacePaneHeader(leaf worklayout.Leaf) {
	hovered := ui.NewSignal(false)
	ui.DynamicOn(func() string {
		a.paneSessionUpdates().Get()
		state := a.leafWorkspaces[leaf.ID]
		if state == nil {
			return tr("Workspace")
		}
		state.TabsRevision().Get()
		state.ActiveTabSignal().Get()
		return state.ActiveTitle()
	}, func(title string) {
		row := ui.Row().Key("pane-header:"+string(leaf.ID)).Style(
			s.Height(design.WorkspacePaneHeaderHeight), s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true),
			s.Padding(0, design.WorkspacePaneHeaderPadding), s.Gap(6), s.Align(s.Center),
		)
		row.OnHover(func(in bool) { hovered.Set(in) })
		row.Children(func() {
			a.paneLeafTitleButton(leaf, title)
			a.paneActiveMark(leaf)
			close := inlineIconButton("close", paneKindCloseLabel(leaf.Kind, title)).Style(s.NoShrink(true)).OnClick(func() { a.closePane(leaf.ID) })
			close.Key("pane-close:" + string(leaf.ID))
			a.paneGrip(leaf, hovered)
		})
	})
}

// paneLeafTitleButton names a terminal or workspace leaf in its header;
// pressing it makes the leaf the active one. A conversation leaf keeps its
// summary press target instead.
func (a *App) paneLeafTitleButton(leaf worklayout.Leaf, title string) {
	button := ui.Box().Key("pane-title:"+string(leaf.ID)).Label(title).Role(ui.RoleButton).Focusable().
		Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center)).OnClick(func() { a.activatePane(leaf.ID) })
	button.Children(func() {
		ui.Text(title).Style(
			s.MinWidth(0), s.SingleLine(true), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500),
		)
	})
}

// paneActiveMark marks the leaf that holds the focus (section 3 and 5). It is a
// shape rather than a colour change, and its name carries the state for
// assistive technology.
func (a *App) paneActiveMark(leaf worklayout.Leaf) {
	ui.Show(func() bool {
		a.paneRevision().Get()
		return a.paneRegion().active == leaf.ID
	}, func() {
		ui.Box().Key("pane-active:"+string(leaf.ID)).Label(tr("Active pane")).Style(
			s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(3), s.Background(a.palette.Accent),
		)
	})
}

// terminalPaneGone draws a terminal leaf whose terminal the host no longer
// holds: a shape that says so, one line of text, and the close control that
// takes the leaf out of the layout (section 9).
func (a *App) terminalPaneGone(leaf worklayout.Leaf, title string) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.Padding(12, 0)).Children(func() {
		ui.Box().Style(s.TextColor(a.palette.Faint)).Children(func() {
			icon("dismiss-circle", design.WorkspacePanePlaceholderIcon)
		})
		ui.Text(tr("This terminal is closed")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		close := inlineIconButton("close", paneKindCloseLabel(leaf.Kind, title)).OnClick(func() { a.closePane(leaf.ID) })
		close.Key("pane-gone-close:" + string(leaf.ID))
	})
}
