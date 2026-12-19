package desktop

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// The workspace region's layout is a display projection
// (docs/workspace-split.md section 9): it lives in the UI, it is saved per
// project, and it is written once a change ends rather than on every frame of a
// drag. This file owns that state: the snapshot the undo stack holds, the saved
// tree's encoding, and the move between projects.

// paneHistoryDepth is how many layout changes the undo stack keeps (section 11).
// Content edits - a reference chip, a draft - never enter it.
const paneHistoryDepth = 10

// paneLayoutSnapshot is one point in the layout's history: the tree, what each
// leaf carried (conversation, host terminal or workspace tabs), the tabs the
// right-column workspace showed for the snapshot's conversation, the active
// leaf and the next pane number.
type paneLayoutSnapshot struct {
	tree       worklayout.Tree
	sessions   map[worklayout.PaneID]string
	terminals  map[worklayout.PaneID]string
	workspaces map[worklayout.PaneID]paneWorkspace
	// right holds the right-column workspace's tabs as the snapshot's
	// conversation had them: a tab dragged out of that workspace leaves it, and
	// undo gives the workspace the tab - with its open document - back.
	right      paneWorkspace
	rightScope string
	active     worklayout.PaneID
	next       int
}

// paneWorkspace is what a workspace leaf carries in a saved or snapshotted
// layout: the surfaces its own workbench holds and the one it shows.
type paneWorkspace struct {
	tabs   []workbench.TabRef
	active int
}

// paneLayout is what a saved tree carries leaf by leaf: a conversation leaf its
// session, a terminal leaf its host terminal, a workspace leaf its tabs.
type paneLayout struct {
	sessions   map[worklayout.PaneID]string
	terminals  map[worklayout.PaneID]string
	workspaces map[worklayout.PaneID]paneWorkspace
}

// rememberPaneLayout pushes the layout a change is about to replace. It is called
// before the tree moves, so one undo returns the exact arrangement the user had,
// and the stack keeps the documented ten steps.
func (a *App) rememberPaneLayout(tree worklayout.Tree) {
	if snapshot, ok := a.paneLayoutSnapshotOf(tree); ok {
		a.pushPaneLayout(snapshot)
	}
}

// paneLayoutSnapshotOf captures the layout tree is about to replace: the tree,
// what every leaf carries, the right-column workspace's tabs for the
// conversation on screen and the active leaf. A change that can still be
// refused captures its snapshot before it touches any workspace and pushes it
// only once it took effect, so a refused gesture leaves no step behind.
func (a *App) paneLayoutSnapshotOf(tree worklayout.Tree) (paneLayoutSnapshot, bool) {
	region := a.paneRegion()
	if tree == nil || region.tree == nil {
		return paneLayoutSnapshot{}, false
	}
	right, rightScope := paneWorkspace{}, ""
	if a.workspace != nil {
		tabs, active := a.workspace.Tabs()
		right, rightScope = paneWorkspace{tabs: tabs, active: active}, a.sessionID
	}
	return paneLayoutSnapshot{
		tree:       tree,
		sessions:   maps.Clone(region.sessions),
		terminals:  maps.Clone(region.terminals),
		workspaces: a.paneWorkspaces(),
		right:      right,
		rightScope: rightScope,
		active:     region.active,
		next:       region.next,
	}, true
}

// pushPaneLayout adds one captured layout to the undo stack, keeping the
// documented ten steps.
func (a *App) pushPaneLayout(snapshot paneLayoutSnapshot) {
	a.paneUndo = append(a.paneUndo, snapshot)
	if len(a.paneUndo) > paneHistoryDepth {
		a.paneUndo = a.paneUndo[len(a.paneUndo)-paneHistoryDepth:]
	}
}

// commitPaneLayout ends one ratio change: the tree already holds the new
// divider, so this writes the layout to the project's entry once, and the
// settled widths reach every leaf's content through one more view.
func (a *App) commitPaneLayout() {
	a.refreshPanelLayout()
	a.savePaneLayout()
}

// commitPaneStructure ends a change that added, moved or removed leaves: the
// view is made again, because the set of leaves it draws changed, and the
// detail scope follows the conversations the new set shows.
func (a *App) commitPaneStructure() {
	a.markPaneLayout()
	a.refreshPanelLayout()
	a.refreshSessionSubscription()
	a.savePaneLayout()
}

// undoPaneLayout puts the layout back one step and writes the restored tree.
// It reports whether there was a step to take.
func (a *App) undoPaneLayout(_ *ui.Context) bool {
	if len(a.paneUndo) == 0 {
		return false
	}
	snapshot := a.paneUndo[len(a.paneUndo)-1]
	a.paneUndo = a.paneUndo[:len(a.paneUndo)-1]
	a.restorePaneLayout(snapshot)
	// The restored region may hold conversations the window was not loading
	// any more, so the detail scope follows them.
	a.refreshSessionSubscription()
	return true
}

// restorePaneLayout applies one snapshot: the tree, its conversations and the
// leaf that held the focus. A restored leaf keeps its own conversation, so undo
// never moves a conversation into another pane's place.
func (a *App) restorePaneLayout(snapshot paneLayoutSnapshot) {
	region := &workspaceRegion{
		tree:      snapshot.tree,
		sessions:  maps.Clone(snapshot.sessions),
		terminals: maps.Clone(snapshot.terminals),
		active:    snapshot.active,
		next:      snapshot.next,
	}
	if _, ok := leafOf(region.tree, region.active); !ok {
		if leaves := worklayout.Leaves(region.tree); len(leaves) > 0 {
			region.active = leaves[0].ID
		}
	}
	previous := a.panes
	a.panes = region
	// Restoring tabs opens surfaces and pulls a dragged-out tab back out of the
	// leaf that holds it now; the restored arrangement is written once when the
	// undo ends.
	a.quietPaneSaves(func() {
		a.restoreWorkspaceTabs(snapshot)
		a.reconcileLeafWorkspaces(snapshot.workspaces)
	})
	if _, ok := leafOf(region.tree, snapshot.active); ok {
		// Opening a restored surface asked for its leaf; the leaf the snapshot
		// had focused keeps the focus (section 11).
		region.active = snapshot.active
	}
	a.reconcilePaneProjections(previous)
	a.markPaneLayout()
	a.refreshPanelLayout()
	if session, ok := region.sessions[region.active]; ok && session != a.sessionID {
		a.selectSession(session)
	}
	a.savePaneLayout()
}

// restoreWorkspaceTabs returns the tabs this undo moved out of a workspace to
// the workspaces the snapshot recorded them in: the right-column workspace's
// conversation scope (snapshot.rightScope, which need not be the conversation
// the window shows now) and every workspace leaf the restored tree keeps. Only
// the states the restore releases give tabs back, so undo returns a dragged-out
// tab with its open document, unsaved edits and autosave (sections 9 and 11).
// A tab the snapshot names that no released leaf holds stays closed: the user
// closed it, and a layout undo never reopens it. A leaf that comes back from a
// close opens its recorded tabs again.
func (a *App) restoreWorkspaceTabs(snapshot paneLayoutSnapshot) {
	restored := map[worklayout.PaneID]worklayout.Leaf{}
	for _, leaf := range worklayout.Leaves(a.paneRegion().tree) {
		restored[leaf.ID] = leaf
	}
	// States this undo releases: the leaves the restored tree no longer holds.
	// A tab only comes back from one of them, sorted by pane so two states never
	// race for one tab in map order.
	panes := make([]worklayout.PaneID, 0, len(a.leafWorkspaces))
	for pane := range a.leafWorkspaces {
		panes = append(panes, pane)
	}
	slices.Sort(panes)
	var releasing []*workbench.State
	for _, pane := range panes {
		state := a.leafWorkspaces[pane]
		if state == nil {
			continue
		}
		if leaf, ok := restored[pane]; ok && leaf.Kind != worklayout.PaneKindSession {
			continue
		}
		releasing = append(releasing, state)
	}
	// returnTab takes one snapshot tab back from the released workspace that
	// holds it now: it reports whether the tab came back.
	returnTab := func(target *workbench.State, tab workbench.TabRef) bool {
		for _, source := range releasing {
			if source == target || !source.HoldsTab(tab.Kind, tab.ID) {
				continue
			}
			if _, ok := source.TransferTab(target, tab.Kind, tab.ID); ok {
				return true
			}
		}
		return false
	}
	if a.workspace != nil && len(releasing) > 0 && len(snapshot.right.tabs) > 0 {
		a.restoreRightWorkspaceTabs(snapshot, releasing, returnTab)
	}
	for _, leaf := range worklayout.Leaves(a.paneRegion().tree) {
		if leaf.Kind != worklayout.PaneKindWorkspace {
			continue
		}
		state := a.leafWorkspaces[leaf.ID]
		fresh := state == nil
		if fresh {
			state = a.createLeafWorkspace(leaf.ID, nil, 0)
		}
		want := snapshot.workspaces[leaf.ID]
		moved := false
		for _, tab := range want.tabs {
			if state.HoldsTab(tab.Kind, tab.ID) {
				continue
			}
			if returnTab(state, tab) {
				moved = true
				continue
			}
			if fresh {
				// Reopen skips a saved tab whose surface is gone instead of
				// leaving an empty tab behind (section 9).
				state.Reopen([]workbench.TabRef{tab}, 0)
			}
		}
		// A leaf that came back from a close takes its saved order and active
		// tab again; a leaf that kept its state is only rearranged when a tab
		// the drag moved out came back, so undo never reselects an active tab
		// the user chose since nor reopens one they closed.
		if len(want.tabs) > 0 && (fresh || moved) {
			state.OrderTabs(want.tabs, want.active)
		}
	}
}

// restoreRightWorkspaceTabs hands the snapshot's right-column tabs back from the
// released leaves that hold them now, in the conversation scope the snapshot
// was taken for. That scope may not be the one the window shows: leaving the
// conversation before the undo must not lose the dragged-out tab.
func (a *App) restoreRightWorkspaceTabs(snapshot paneLayoutSnapshot, releasing []*workbench.State, returnTab func(*workbench.State, workbench.TabRef) bool) {
	held, _ := a.workspace.ScopeTabs(snapshot.rightScope)
	missing := make([]workbench.TabRef, 0, len(snapshot.right.tabs))
	for _, tab := range snapshot.right.tabs {
		if tabHeld(held, tab) {
			continue
		}
		if anyHoldsTab(releasing, tab) {
			missing = append(missing, tab)
		}
	}
	if len(missing) == 0 {
		return
	}
	a.workspace.WithScope(snapshot.rightScope, func() {
		moved := false
		for _, tab := range missing {
			if a.workspace.HoldsTab(tab.Kind, tab.ID) {
				continue
			}
			if returnTab(a.workspace, tab) {
				moved = true
			}
		}
		if moved {
			a.workspace.OrderTabs(snapshot.right.tabs, snapshot.right.active)
		}
	})
}

// tabHeld reports whether tabs holds tab.
func tabHeld(tabs []workbench.TabRef, tab workbench.TabRef) bool {
	for _, held := range tabs {
		if held.Kind == tab.Kind && held.ID == tab.ID {
			return true
		}
	}
	return false
}

// anyHoldsTab reports whether one of the states holds tab.
func anyHoldsTab(states []*workbench.State, tab workbench.TabRef) bool {
	for _, state := range states {
		if state.HoldsTab(tab.Kind, tab.ID) {
			return true
		}
	}
	return false
}

// paneLayoutEntry is the saved shape of the region on screen for the project
// the window belongs to.
func (a *App) paneLayoutEntry() (contracts.WorkspaceLayout, bool) {
	if a.projectID == "" || a.panes == nil || a.panes.tree == nil {
		return contracts.WorkspaceLayout{}, false
	}
	return contracts.WorkspaceLayout{
		Version: contracts.WorkspaceLayoutVersion,
		Root:    encodePaneLayout(a.panes.tree, a.paneLayout()),
		Active:  string(a.panes.active),
	}, true
}

// paneLayout is the payload of the region on screen: what every leaf carries
// right now.
func (a *App) paneLayout() paneLayout {
	region := a.paneRegion()
	return paneLayout{
		sessions:   region.sessions,
		terminals:  region.terminals,
		workspaces: a.paneWorkspaces(),
	}
}

// savedPaneLayout reports the entry a project has, including one a save held
// back during an apply has not written yet.
func (a *App) savedPaneLayout(project string) (contracts.WorkspaceLayout, bool) {
	if layout, ok := a.paneSavePending[project]; ok {
		return layout, true
	}
	layout, ok := a.state.Settings.WorkspaceLayouts[project]
	return layout, ok
}

// savePaneLayout writes the current tree into this project's saved layout. A
// change that left the saved tree as it was writes nothing: the store hears of
// a layout once its change ends, not on every step of it. While a snapshot is
// being applied the entry goes to paneSavePending instead: writing the
// settings store would re-enter apply in the middle of the read-back, and
// dropping it would lose the layout being left (see App.applying).
//
// A project the host no longer lists is never saved: deleting a project takes
// its layout with it (section 9), and the layout the window holds while an
// apply settles the deleted project must not bring the entry back. A project
// with no entry yet that sits on the plain single canvas leaf stores nothing
// either: that is what a missing entry opens on, so the entry would carry no
// arrangement of its own.
func (a *App) savePaneLayout() {
	if a.paneSaveQuiet > 0 {
		return
	}
	layout, ok := a.paneLayoutEntry()
	if !ok || !a.hasProject(a.projectID) {
		return
	}
	saved, found := a.savedPaneLayout(a.projectID)
	if found && reflect.DeepEqual(saved, layout) {
		return
	}
	if !found && a.paneLayoutIsDefaultCanvas() {
		return
	}
	if a.applying {
		if a.paneSavePending == nil {
			a.paneSavePending = map[string]contracts.WorkspaceLayout{}
		}
		a.paneSavePending[a.projectID] = layout
		return
	}
	a.writePaneLayout(a.projectID, layout)
}

// hasProject reports whether the host still lists the project. A snapshot
// that deleted a project drops its layout, and no path may write it back
// before the next prune (section 9).
func (a *App) hasProject(id string) bool {
	for _, project := range a.state.Projects {
		if project.ID == id {
			return true
		}
	}
	return false
}

// paneLayoutIsDefaultCanvas reports whether the region on screen is just the
// single conversation leaf showing the new-conversation canvas.
func (a *App) paneLayoutIsDefaultCanvas() bool {
	if a.panes == nil || a.panes.tree == nil {
		return false
	}
	leaves := worklayout.Leaves(a.panes.tree)
	if len(leaves) != 1 || leaves[0].Kind != worklayout.PaneKindSession {
		return false
	}
	return a.panes.sessions[leaves[0].ID] == ""
}

// writePaneLayout stores one project's layout and tells the settings store
// once.
func (a *App) writePaneLayout(project string, layout contracts.WorkspaceLayout) {
	if project == "" {
		return
	}
	if a.state.Settings.WorkspaceLayouts == nil {
		a.state.Settings.WorkspaceLayouts = map[string]contracts.WorkspaceLayout{}
	}
	a.state.Settings.WorkspaceLayouts[project] = layout
	a.saveSettings()
}

// flushPaneLayoutSaves writes the layouts savePaneLayout held back while a
// snapshot was being applied. It runs once the outermost apply has returned,
// so the settings write is no longer inside a read-back.
func (a *App) flushPaneLayoutSaves() {
	if len(a.paneSavePending) == 0 {
		return
	}
	pending := a.paneSavePending
	a.paneSavePending = nil
	changed := false
	for project, layout := range pending {
		// A project the apply deleted takes its layout with it: the pending
		// entry belongs to a layout the window only held on its way out.
		if project == "" || !a.hasProject(project) {
			continue
		}
		if saved, ok := a.state.Settings.WorkspaceLayouts[project]; ok && reflect.DeepEqual(saved, layout) {
			continue
		}
		if a.state.Settings.WorkspaceLayouts == nil {
			a.state.Settings.WorkspaceLayouts = map[string]contracts.WorkspaceLayout{}
		}
		a.state.Settings.WorkspaceLayouts[project] = layout
		changed = true
	}
	// A window's job queue takes the settings update and its read-back
	// arrives through the normal event path. A tester has no window: dispatch
	// would run the update synchronously and read a snapshot back over the
	// caller's own state, so the entry stays in the in-memory settings for the
	// next write.
	if changed && a.win != nil {
		a.saveSettings()
	}
}

// loadPaneLayout restores one project's saved layout, or opens a single leaf
// holding the conversation the window already shows. A layout the reader cannot
// trust - another version, a damaged tree - is replaced by that single leaf
// instead of half-drawn.
func (a *App) loadPaneLayout(project string, focusSaved bool) {
	a.paneUndo = nil
	seed := a.sessionID
	if !a.sessionInProject(seed, project) {
		// A leaf of another project's conversation would drag the window
		// back to that project on the next selection, so a fresh
		// layout opens on the canvas instead.
		seed = ""
	}
	layout, ok := a.savedPaneLayout(project)
	if !ok || layout.Version != contracts.WorkspaceLayoutVersion {
		a.openPaneLayout(newPaneRegion(seed), nil, focusSaved)
		return
	}
	tree, saved, ok := decodePaneLayout(layout.Root)
	if !ok {
		a.openPaneLayout(newPaneRegion(seed), nil, focusSaved)
		return
	}
	region := &workspaceRegion{tree: tree, sessions: saved.sessions, terminals: saved.terminals, next: nextPaneNumber(saved.sessions)}
	region.active = worklayout.PaneID(layout.Active)
	if _, ok := leafOf(tree, region.active); !ok {
		region.active = worklayout.Leaves(tree)[0].ID
	}
	a.openPaneLayout(region, saved.workspaces, focusSaved)
}

// openPaneLayout installs one region. focusSaved re-selects the conversation
// the saved layout carried (its active leaf's, or the first conversation leaf
// when the saved active leaf is a terminal or workspace leaf), which is what a
// project switch does; otherwise the conversation the window is already on
// takes the active leaf, so a navigation never jumps away from the row the
// user pressed.
func (a *App) openPaneLayout(region *workspaceRegion, workspaces map[worklayout.PaneID]paneWorkspace, focusSaved bool) {
	previous := a.panes
	var previousWorkspaces map[worklayout.PaneID]paneWorkspace
	if previous != nil {
		previousWorkspaces = a.paneWorkspaces()
	}
	a.panes = region
	// A loaded layout owns its leaves: leaf states are rebuilt from the saved
	// tabs, never kept by a shared pane ID from another project (section 9).
	rebuilt := a.replaceLeafWorkspaces(workspaces)
	currentWorkspaces := a.paneWorkspaces()
	a.reconcilePaneProjections(previous)
	a.markPaneLayout()
	// A project switch that lands on the same arrangement - one leaf showing
	// the canvas - needs no rebuilt view: a rebuild in the middle of another
	// surface's scroll would move what that surface was revealing. A leaf
	// whose state was rebuilt is made again even when the arrangement matches.
	if previous == nil || rebuilt || !samePaneArrangement(previous, region, previousWorkspaces, currentWorkspaces) {
		a.refreshPanelLayout()
	}
	if !focusSaved {
		a.rememberPaneSelection(a.sessionID)
		return
	}
	session := paneFocusedSession(region)
	if !a.sessionInProject(session, a.projectID) {
		session = ""
	}
	if session == a.sessionID {
		return
	}
	savedActive := region.active
	// A layout without a conversation leaf has none for the selection to follow:
	// selecting the canvas updates the selection and the canvas only, never
	// opening a conversation leaf the layout never had (rememberPaneSelection,
	// section 9).
	a.selectSession(session)
	// Selecting the conversation does not take the focus away from the saved
	// active terminal or workspace leaf: the saved layout's active leaf is
	// restored as it was (sections 3 and 9).
	if a.paneRegion().active != savedActive {
		a.paneRegion().active = savedActive
		a.markPaneLayout()
		a.refreshPanelLayout()
	}
	// The restored active leaf is what the project keeps: a selection change
	// above may have settled the region on another leaf before the saved one
	// came back.
	a.savePaneLayout()
}

// paneFocusedSession is the conversation a restored layout selects: the one
// its active leaf shows, or when that leaf is a terminal or workspace leaf the
// first conversation leaf (the canvas counts), else the canvas. A project
// switch never leaves the previous project's conversation selected (sections 3
// and 9).
func paneFocusedSession(region *workspaceRegion) string {
	if session, ok := region.sessions[region.active]; ok {
		return session
	}
	for _, leaf := range worklayout.Leaves(region.tree) {
		if leaf.Kind != worklayout.PaneKindSession {
			continue
		}
		if session, ok := region.sessions[leaf.ID]; ok {
			return session
		}
	}
	return ""
}

// samePaneArrangement reports whether two regions draw the same leaves holding
// the same conversations, terminals and workspace tabs, which is what makes a
// switch invisible.
func samePaneArrangement(before, after *workspaceRegion, beforeWorkspaces, afterWorkspaces map[worklayout.PaneID]paneWorkspace) bool {
	left, right := worklayout.Leaves(before.tree), worklayout.Leaves(after.tree)
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] || before.sessions[left[i].ID] != after.sessions[right[i].ID] ||
			before.terminals[left[i].ID] != after.terminals[right[i].ID] ||
			!reflect.DeepEqual(beforeWorkspaces[left[i].ID], afterWorkspaces[right[i].ID]) {
			return false
		}
	}
	return true
}

// sessionInProject reports whether a conversation belongs to the project whose
// layout is being opened.
func (a *App) sessionInProject(session, project string) bool {
	if session == "" {
		return true
	}
	for _, s := range a.state.Sessions {
		if s.ID == session {
			return s.ProjectID == project
		}
	}
	return false
}

// switchPaneLayout is the one entry for moving to another project's layout
// (section 9): the project being left keeps the tree it shows - its active
// leaf and every leaf's conversation - the project entered restores its own
// tree, and the detail scope follows the conversations that layout holds.
// focusSaved re-selects the conversation the saved layout had active;
// otherwise the conversation already on screen takes the active leaf.
func (a *App) switchPaneLayout(project string, focusSaved bool) {
	a.switchPaneLayoutSaved(project, focusSaved, false)
}

// switchPaneLayoutSaved is switchPaneLayout with control over writing the
// project being left. leftSaved reports that the caller already saved it
// before a navigation settled the region on the canvas (selectCreatedProject):
// saving again here would write the canvas in place of the conversation the
// left project's active leaf showed.
func (a *App) switchPaneLayoutSaved(project string, focusSaved, leftSaved bool) {
	if project == a.projectID {
		return
	}
	// Write the layout being left while the window still belongs to it: a
	// selection change settles the region first, and whatever it holds is
	// what coming back must find. A switch inside an applied snapshot holds
	// the entry in paneSavePending instead, and the apply flushes it once the
	// read-back ends (see savePaneLayout).
	if !leftSaved {
		a.savePaneLayout()
	}
	a.projectID = project
	a.loadPaneLayout(project, focusSaved)
	a.refreshSessionSubscription()
}

// prunePaneLayouts drops the layouts of projects the host no longer has, which is
// what keeps a deleted project from leaving its tree behind.
func (a *App) prunePaneLayouts(projects []contracts.Project) {
	layouts := a.state.Settings.WorkspaceLayouts
	if len(layouts) == 0 {
		return
	}
	keep := make(map[string]bool, len(projects))
	for _, project := range projects {
		keep[project.ID] = true
	}
	pruned := false
	for project := range layouts {
		if keep[project] {
			continue
		}
		delete(layouts, project)
		pruned = true
	}
	if pruned {
		a.saveSettings()
	}
}

// encodePaneLayout turns a tree into the saved shape: a leaf carries its pane,
// its kind and what it shows (a conversation, a host terminal or the tabs of
// its own workbench), a split carries its axis and ratio.
func encodePaneLayout(tree worklayout.Tree, layout paneLayout) contracts.WorkspaceLayoutNode {
	switch node := tree.(type) {
	case *worklayout.Leaf:
		saved := contracts.WorkspaceLayoutNode{Pane: string(node.ID), Kind: paneKindName(node.Kind)}
		switch node.Kind {
		case worklayout.PaneKindTerminal:
			saved.Terminal = layout.terminals[node.ID]
		case worklayout.PaneKindWorkspace:
			workspace := layout.workspaces[node.ID]
			saved.ActiveTab = workspace.active
			for _, tab := range workspace.tabs {
				saved.Tabs = append(saved.Tabs, contracts.WorkspaceLayoutTab{Kind: tab.Kind, ID: tab.ID})
			}
		default:
			saved.Session = layout.sessions[node.ID]
		}
		return saved
	case *worklayout.Split:
		first := encodePaneLayout(node.First, layout)
		second := encodePaneLayout(node.Second, layout)
		return contracts.WorkspaceLayoutNode{
			Axis:   paneAxisName(node.Axis),
			Ratio:  node.Ratio,
			First:  &first,
			Second: &second,
		}
	}
	return contracts.WorkspaceLayoutNode{}
}

// decodePaneLayout reads a saved tree and what its leaves carry. A node that
// mixes a leaf with split children, names an unknown kind, repeats a pane ID,
// lacks one of its two children, names a terminal leaf without its terminal or
// puts one terminal in two leaves is refused whole: one terminal lives in at
// most one leaf (section 1).
func decodePaneLayout(node contracts.WorkspaceLayoutNode) (worklayout.Tree, paneLayout, bool) {
	layout := paneLayout{
		sessions:   map[worklayout.PaneID]string{},
		terminals:  map[worklayout.PaneID]string{},
		workspaces: map[worklayout.PaneID]paneWorkspace{},
	}
	seen := map[worklayout.PaneID]bool{}
	terminals := map[string]bool{}
	tree, ok := decodePaneNode(node, &layout, seen, terminals)
	if !ok || tree == nil || len(seen) == 0 {
		return nil, paneLayout{}, false
	}
	return tree, layout, true
}

func decodePaneNode(node contracts.WorkspaceLayoutNode, layout *paneLayout, seen map[worklayout.PaneID]bool, terminals map[string]bool) (worklayout.Tree, bool) {
	if node.Pane != "" {
		if node.First != nil || node.Second != nil {
			return nil, false
		}
		kind, ok := paneKindOf(node.Kind)
		if !ok {
			return nil, false
		}
		id := worklayout.PaneID(node.Pane)
		if seen[id] {
			return nil, false
		}
		seen[id] = true
		// What a leaf carries is per kind: a session saves its conversation, a
		// terminal its host terminal, a workspace its own tabs. The fields of
		// the other kinds stay empty rather than borrowing another meaning.
		switch kind {
		case worklayout.PaneKindTerminal:
			if node.Terminal == "" || terminals[node.Terminal] {
				return nil, false
			}
			terminals[node.Terminal] = true
			layout.terminals[id] = node.Terminal
		case worklayout.PaneKindWorkspace:
			workspace := paneWorkspace{active: max(node.ActiveTab, 0)}
			for _, tab := range node.Tabs {
				if tab.Kind == "" {
					return nil, false
				}
				workspace.tabs = append(workspace.tabs, workbench.TabRef{Kind: tab.Kind, ID: tab.ID})
			}
			if workspace.active >= len(workspace.tabs) {
				workspace.active = 0
			}
			layout.workspaces[id] = workspace
		default:
			layout.sessions[id] = node.Session
		}
		return &worklayout.Leaf{Kind: kind, ID: id}, true
	}
	if node.First == nil || node.Second == nil {
		return nil, false
	}
	axis, ok := paneAxisOf(node.Axis)
	if !ok {
		return nil, false
	}
	ratio := node.Ratio
	if !(ratio > 0 && ratio < 1) {
		ratio = .5
	}
	first, ok := decodePaneNode(*node.First, layout, seen, terminals)
	if !ok {
		return nil, false
	}
	second, ok := decodePaneNode(*node.Second, layout, seen, terminals)
	if !ok {
		return nil, false
	}
	return &worklayout.Split{Axis: axis, Ratio: ratio, First: first, Second: second}, true
}

// paneKindName and paneKindOf spell a leaf's kind for the saved layout.
func paneKindName(kind worklayout.PaneKind) string {
	switch kind {
	case worklayout.PaneKindTerminal:
		return "terminal"
	case worklayout.PaneKindWorkspace:
		return "workspace"
	default:
		return "session"
	}
}

func paneKindOf(name string) (worklayout.PaneKind, bool) {
	switch name {
	case "session":
		return worklayout.PaneKindSession, true
	case "terminal":
		return worklayout.PaneKindTerminal, true
	case "workspace":
		return worklayout.PaneKindWorkspace, true
	}
	return 0, false
}

// paneAxisName and paneAxisOf spell a split's orientation.
func paneAxisName(axis worklayout.Axis) string {
	if axis == worklayout.AxisVertical {
		return "vertical"
	}
	return "horizontal"
}

func paneAxisOf(name string) (worklayout.Axis, bool) {
	switch name {
	case "horizontal":
		return worklayout.AxisHorizontal, true
	case "vertical":
		return worklayout.AxisVertical, true
	}
	return 0, false
}

// nextPaneNumber is the first pane number a restored layout may mint, so a new
// leaf never shadows one the layout already holds.
func nextPaneNumber(sessions map[worklayout.PaneID]string) int {
	next := 1
	for pane := range sessions {
		index, ok := strings.CutPrefix(string(pane), "conversation-")
		if !ok {
			continue
		}
		if number, err := strconv.Atoi(index); err == nil && number >= next {
			next = number + 1
		}
	}
	return next
}
