package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// terminalWorkspaceApp is the fixture with the right-column workspace open on
// the project's terminal, which is where a terminal tab drag starts.
func terminalWorkspaceApp(t *testing.T) (*App, *ui.Tester, string) {
	t.Helper()
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	a.sidebar = false
	a.right = true
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenSurface("terminal")
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	return a, tt, terminalID
}

// tcTabDrag presses a workspace tab chip, moves past the drag threshold and
// holds the pointer over to, the way a held pointer does.
func tcTabDrag(t *testing.T, tt *ui.Tester, label string, to ui.Point) {
	t.Helper()
	chip, ok := tt.Find(label)
	if !ok {
		t.Fatalf("tab chip %q missing among %v", label, tt.Texts())
	}
	from := chip.Center()
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
}

// Dragging the workspace's terminal tab to a conversation leaf's edge splits
// that leaf into a terminal leaf (sections 3 and 7): the tab leaves the
// workspace, the leaf owns its own terminal surface, and closing the leaf only
// detaches the view - the host terminal keeps running (section 9).
func TestTerminalTabDragSplitsIntoATerminalLeaf(t *testing.T) {
	a, tt, terminalID := terminalWorkspaceApp(t)
	if a.workspace.TabCount() != 1 {
		t.Fatalf("fixture workspace has %d tabs, want the terminal tab", a.workspace.TabCount())
	}
	area := conversationAreaBox(t, tt)
	to := ui.Point{X: area.X + area.W/5, Y: area.Center().Y}
	tcTabDrag(t, tt, "Terminal", to)
	drop := a.paneDrop()
	if drop.Target == "" || drop.Payload != worklayout.PayloadTerminal || drop.Disabled || drop.Intent.Kind != worklayout.IntentSplit {
		t.Fatalf("terminal band = %+v, want an enabled terminal split", drop)
	}
	tt.Release(to)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("the drop left %d leaves, want 2", len(leaves))
	}
	terminalLeaf, sessionLeaf := leaves[0], leaves[1]
	if terminalLeaf.Kind != worklayout.PaneKindTerminal || sessionLeaf.Kind != worklayout.PaneKindSession {
		t.Fatalf("leaves = %+v, want a terminal leaf left of the conversation", leaves)
	}
	if got := a.paneRegion().terminals[terminalLeaf.ID]; got != terminalID {
		t.Fatalf("the terminal leaf shows %q, want terminal-1", got)
	}
	if a.workspace.TabCount() != 0 {
		t.Fatalf("the terminal stayed a workspace tab: %d tabs", a.workspace.TabCount())
	}
	state := a.leafWorkspaces[terminalLeaf.ID]
	if state == nil || state.TabCount() != 1 {
		t.Fatalf("the terminal leaf has no terminal surface of its own: %+v", state)
	}
	if a.paneRegion().active != terminalLeaf.ID {
		t.Fatalf("active leaf = %q, want the new terminal leaf", a.paneRegion().active)
	}
	if _, ok := tt.Find("Close terminal Terminal"); !ok {
		t.Fatalf("the terminal leaf has no header among %v", tt.Texts())
	}
	// The leaf renders the workbench's terminal surface; the fixture has no
	// native window, so that surface says it cannot open one rather than
	// drawing a terminal.
	if !tt.HasText("Unable to open terminal") {
		t.Fatalf("the terminal leaf drew no terminal surface among %v", tt.Texts())
	}
	// An inactive terminal leaf keeps showing its terminal.
	a.activatePane(sessionLeaf.ID)
	tt.Frame()
	if !tt.HasText("Unable to open terminal") {
		t.Fatal("the terminal surface disappeared when its leaf went inactive")
	}
	a.activatePane(terminalLeaf.ID)
	tt.Frame()
	if err := tt.Click("Close terminal Terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	after := worklayout.Leaves(a.paneRegion().tree)
	if len(after) != 1 || after[0].ID != sessionLeaf.ID {
		t.Fatalf("closing the terminal leaf left %+v, want the conversation leaf", after)
	}
	if a.leafWorkspaces[terminalLeaf.ID] != nil {
		t.Fatal("the closed terminal leaf kept its workbench state")
	}
	if _, ok := a.terminalByID(terminalID); !ok {
		t.Fatal("closing the terminal leaf removed the host terminal")
	}
	snapshot := desktopSnapshot(t, a.service, a.sessionID)
	if len(snapshot.Terminals) != 1 || snapshot.Terminals[0].ID != terminalID || snapshot.Terminals[0].Status != "running" {
		t.Fatalf("host terminal after close: %+v", snapshot.Terminals)
	}
}

// A terminal that ended keeps its leaf in place and shows the placeholder with
// the close control that takes the leaf out (section 9): the layout is not
// reflowed behind the user's back.
func TestTerminalLeafShowsPlaceholderWhenTerminalEnded(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	a.sidebar, a.right = false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	if _, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID); !ok {
		t.Fatal("the terminal leaf did not open")
	}
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	terminalLeaf := leaves[1]
	if terminalLeaf.Kind != worklayout.PaneKindTerminal {
		t.Fatalf("leaves = %+v, want a terminal leaf", leaves)
	}
	desktopExecute(t, a.service, contracts.Command{Kind: "terminal.close", ID: terminalID})
	a.apply(desktopSnapshot(t, a.service, a.sessionID))
	tt.Frame()
	if !tt.HasText("This terminal is closed") {
		t.Fatalf("the ended terminal drew no placeholder: %v", tt.Texts())
	}
	if kept := worklayout.Leaves(a.paneRegion().tree); len(kept) != 2 || kept[1].ID != terminalLeaf.ID {
		t.Fatalf("the ended terminal's leaf moved: %+v", kept)
	}
	// The leaf's own workbench followed the snapshot too: the ended terminal
	// left its tab instead of keeping a dead view behind the placeholder.
	if state := a.leafWorkspaces[terminalLeaf.ID]; state != nil && (state.ShowsTerminal(terminalID) || state.TabCount() != 0) {
		t.Fatalf("the ended terminal kept its tab: %d tabs", state.TabCount())
	}
	if err := tt.Click("Close terminal Missing terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if after := worklayout.Leaves(a.paneRegion().tree); len(after) != 1 || after[0].Kind != worklayout.PaneKindSession {
		t.Fatalf("closing the placeholder left %+v, want the conversation leaf", after)
	}
}

// A terminal leaf keeps sixty columns (section 3): at a 7.8 point cell a
// 450 point half cannot hold them, so the band is greyed; without a measured
// cell width the terminal's own 360 point floor applies and the same band fits.
func TestTerminalLeafKeepsSixtyColumns(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	a.sidebar = false
	tt := ui.NewTester(a.View, 900, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tt.Frame()
	leaf := worklayout.Leaves(a.paneRegion().tree)[0]
	if a.terminalCellWidth <= 0 {
		t.Fatalf("the terminal cell width was not measured: %g", a.terminalCellWidth)
	}
	if got, want := a.paneConstraints().MinSize(worklayout.PaneKindTerminal).W, float64(worklayout.TerminalMinColumns)*a.terminalCellWidth; got < want {
		t.Fatalf("terminal floor = %g, want at least %g (60 columns)", got, want)
	}
	intent, disabled := a.paneDropIntent(terminalPaneDrag(terminalID, "Terminal"), leaf, worklayout.ZoneLeft)
	if intent.Kind != worklayout.IntentSplit || !disabled {
		t.Fatalf("terminal band = %+v disabled %v, want a greyed split: a 450 point half is under 60 columns", intent, disabled)
	}
	a.terminalCellWidth = 0
	if _, disabled := a.paneDropIntent(terminalPaneDrag(terminalID, "Terminal"), leaf, worklayout.ZoneLeft); disabled {
		t.Fatal("the terminal fallback minimum greyed a band that holds two 360 point leaves")
	}
}

// The command palette is the keyboard path to the same splits a tab drop makes
// (section 11): a terminal leaf and a workspace leaf open beside the active one.
func TestPaletteOpensTerminalAndWorkspaceLeaves(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	a.sidebar = false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1900, 880)
	tt.Frame()
	var rows []paletteRow
	a.palettePaneRows(&rows, "pane", "")
	keys := map[string]bool{}
	for _, row := range rows {
		keys[row.key] = true
	}
	for _, key := range []string{"pane-terminal:" + terminalID, "pane-workspace"} {
		if !keys[key] {
			t.Fatalf("the palette lost the %q row: %+v", key, keys)
		}
	}
	if !a.runPaneCommand(nil, "pane:terminal:"+terminalID) {
		t.Fatal("the terminal command was not handled")
	}
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 || leaves[1].Kind != worklayout.PaneKindTerminal || a.paneRegion().terminals[leaves[1].ID] != terminalID {
		t.Fatalf("the terminal command left %+v", leaves)
	}
	if !a.runPaneCommand(nil, "pane:workspace") {
		t.Fatal("the workspace command was not handled")
	}
	tt.Frame()
	leaves = worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 3 || leaves[2].Kind != worklayout.PaneKindWorkspace {
		t.Fatalf("the workspace command left %+v", leaves)
	}
	if a.leafWorkspaces[leaves[2].ID] == nil {
		t.Fatal("the workspace leaf has no workbench state of its own")
	}
	// Moving a terminal leaf with the palette keeps the selected conversation:
	// the active leaf is not a conversation leaf.
	selected := a.sessionID
	terminalLeaf := leaves[1].ID
	a.activatePane(terminalLeaf)
	if !a.runPaneCommand(nil, "pane:move") {
		t.Fatal("the move command was not handled")
	}
	tt.Frame()
	if a.sessionID != selected {
		t.Fatalf("moving a terminal leaf changed the selected conversation to %q", a.sessionID)
	}
	if moved := worklayout.Leaves(a.paneRegion().tree); len(moved) != 3 {
		t.Fatalf("the move changed the leaf count: %+v", moved)
	}
}

// Dragging a workspace tab to another leaf's edge pulls that surface out into a
// workspace leaf of its own: the leaf owns a separate workbench state, so two
// workspace leaves never share tabs or the active surface, and closing one
// leaves the other untouched (section 9).
func TestWorkspaceTabDragMakesIndependentWorkspaceLeaves(t *testing.T) {
	a := testApp(t)
	a.sidebar = false
	a.right = true
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenSurface("files")
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	area := conversationAreaBox(t, tt)
	to := ui.Point{X: area.X + area.W/5, Y: area.Center().Y}
	tcTabDrag(t, tt, "Files", to)
	drop := a.paneDrop()
	if drop.Payload != worklayout.PayloadWorkspace || drop.Disabled || drop.Intent.Pane != worklayout.PaneKindWorkspace {
		t.Fatalf("workspace band = %+v, want an enabled workspace split", drop)
	}
	tt.Release(to)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 || leaves[0].Kind != worklayout.PaneKindWorkspace || leaves[1].Kind != worklayout.PaneKindSession {
		t.Fatalf("leaves = %+v, want a workspace leaf beside the conversation", leaves)
	}
	first := leaves[0].ID
	firstState := a.leafWorkspaces[first]
	if firstState == nil || firstState.TabCount() != 1 {
		t.Fatalf("the workspace leaf has no workbench of its own: %+v", firstState)
	}
	if tabs, _ := firstState.Tabs(); tabs[0].Kind != "files" {
		t.Fatalf("the workspace leaf shows %+v, want the dragged files tab", tabs)
	}
	// A second workspace leaf beside the first: its own state, its own tabs.
	if _, ok := a.openWorkspacePane(first, worklayout.SideRight, workbench.TabRef{}); !ok {
		t.Fatal("the second workspace leaf did not open")
	}
	tt.Frame()
	leaves = worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 3 || leaves[1].Kind != worklayout.PaneKindWorkspace {
		t.Fatalf("leaves = %+v, want two workspace leaves beside the conversation", leaves)
	}
	second := leaves[1].ID
	secondState := a.leafWorkspaces[second]
	if secondState == nil || secondState == firstState {
		t.Fatal("the two workspace leaves share one workbench state")
	}
	firstState.OpenSurface("history")
	tt.Frame()
	if firstTabs, _ := firstState.Tabs(); len(firstTabs) != 2 || firstTabs[1].Kind != "history" {
		t.Fatalf("the first leaf's tabs = %+v", firstTabs)
	}
	if secondTabs, _ := secondState.Tabs(); len(secondTabs) != 0 {
		t.Fatalf("a tab in one leaf reached the other: %+v", secondTabs)
	}
	// Closing the first leaf leaves the second leaf, its state and its tabs.
	a.closePane(first)
	tt.Frame()
	if a.leafWorkspaces[first] != nil {
		t.Fatal("the closed workspace leaf kept its state")
	}
	if a.leafWorkspaces[second] != secondState {
		t.Fatal("closing a workspace leaf disturbed its sibling's state")
	}
	if after := worklayout.Leaves(a.paneRegion().tree); len(after) != 2 || after[0].ID != second {
		t.Fatalf("closing the first workspace leaf left %+v", after)
	}
	// Undo puts the leaf back with the tabs it held.
	if !a.undoPaneLayout(nil) {
		t.Fatal("undo had nothing to restore")
	}
	tt.Frame()
	restored := worklayout.Leaves(a.paneRegion().tree)
	if len(restored) != 3 || restored[0].ID != first || restored[0].Kind != worklayout.PaneKindWorkspace {
		t.Fatalf("undo restored %+v, want the workspace leaf back", restored)
	}
	back := a.leafWorkspaces[first]
	if back == nil {
		t.Fatal("the restored workspace leaf has no workbench state")
	}
	if tabs, active := back.Tabs(); len(tabs) != 2 || tabs[0].Kind != "files" || tabs[1].Kind != "history" || active != 1 {
		t.Fatalf("the restored workspace leaf tabs = %+v active %d", tabs, active)
	}
}

// A terminal leaf's header grip moves the whole leaf (section 7): the terminal
// stays in the same leaf identity, its surface and host terminal included.
func TestTerminalLeafHeaderDragMovesTheLeaf(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	a.sidebar = false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1900, 880)
	tt.Frame()
	terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideLeft, terminalID)
	if !ok {
		t.Fatal("the terminal leaf did not open")
	}
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 || leaves[0].ID != terminalLeaf {
		t.Fatalf("leaves = %+v, want the terminal leaf on the left", leaves)
	}
	header, ok := tt.Find("Close terminal Terminal")
	if !ok {
		t.Fatalf("the terminal leaf header is missing among %v", tt.Texts())
	}
	tt.MoveTo(header.Center())
	tt.Frame()
	grip, ok := tt.Find("Move terminal Terminal")
	if !ok {
		t.Fatal("the terminal leaf shows no grip while the pointer is on its header")
	}
	sessionLeaf := leaves[1].ID
	box := paneLeafBox(a, sessionLeaf)
	to := ui.Point{X: float32(box.Right()) - 2, Y: float32(box.Y) + float32(box.H)/2}
	from := grip.Center()
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	drop := a.paneDrop()
	if drop.Intent.Kind != worklayout.IntentMove || drop.Disabled {
		t.Fatalf("terminal header drop = %+v, want an enabled move", drop)
	}
	tt.Release(to)
	tt.Frame()
	after := worklayout.Leaves(a.paneRegion().tree)
	if len(after) != 2 || after[0].ID != sessionLeaf || after[1].ID != terminalLeaf {
		t.Fatalf("the moved terminal leaf sits at %+v, want it right of the conversation", after)
	}
	if a.paneRegion().terminals[terminalLeaf] != terminalID {
		t.Fatalf("the moved leaf shows terminal %q, want terminal-1", a.paneRegion().terminals[terminalLeaf])
	}
	if a.leafWorkspaces[terminalLeaf] == nil || a.leafWorkspaces[terminalLeaf].TabCount() != 1 {
		t.Fatal("the moved terminal leaf lost its terminal surface")
	}
}

// Every leaf kind is part of the project's saved layout: a terminal leaf keeps
// its host terminal and a workspace leaf the tabs its own workbench shows.
// Switching projects and coming back restores them, a fresh window reads the
// same layout, and deleting the project drops it (section 9).
func TestTerminalAndWorkspaceLeavesPersistPerProject(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondProjectID := addDesktopProject(t, a)
	a.sidebar = false
	a.selectSession(firstID)
	tt := ui.NewTester(a.View, 1900, 880)
	tt.Frame()
	terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID)
	if !ok {
		t.Fatal("the terminal leaf did not open")
	}
	workspaceLeaf, ok := a.openWorkspacePane(terminalLeaf, worklayout.SideRight, workbench.TabRef{Kind: "files", ID: "files"})
	if !ok {
		t.Fatal("the workspace leaf did not open")
	}
	tt.Frame()
	a.leafWorkspaces[workspaceLeaf].OpenSurface("history")
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 3 || leaves[0].Kind != worklayout.PaneKindSession ||
		leaves[1].Kind != worklayout.PaneKindTerminal || leaves[2].Kind != worklayout.PaneKindWorkspace {
		t.Fatalf("leaves = %+v, want a conversation, a terminal and a workspace leaf", leaves)
	}
	if a.paneRegion().active != workspaceLeaf {
		t.Fatalf("active leaf = %q, want the workspace leaf", a.paneRegion().active)
	}
	saved, ok := a.state.Settings.WorkspaceLayouts[projectID]
	if !ok {
		t.Fatal("the layout of three leaf kinds was not saved")
	}
	_, layout, ok := decodePaneLayout(saved.Root)
	if !ok {
		t.Fatalf("the saved layout does not decode: %+v", saved)
	}
	if layout.sessions[leaves[0].ID] != firstID || layout.terminals[terminalLeaf] != terminalID {
		t.Fatalf("the saved layout lost a leaf's payload: %+v", layout)
	}
	workspace := layout.workspaces[workspaceLeaf]
	if len(workspace.tabs) != 2 || workspace.tabs[0] != (workbench.TabRef{Kind: "files", ID: "files"}) ||
		workspace.tabs[1].Kind != "history" || workspace.active != 1 {
		t.Fatalf("the saved workspace leaf = %+v, want its files and history tabs", workspace)
	}
	// Switching projects saves this layout and coming back restores it.
	a.selectComposerProject(projectBy(t, a, secondProjectID))
	tt.Frame()
	a.selectComposerProject(projectBy(t, a, projectID))
	tt.Frame()
	back := worklayout.Leaves(a.paneRegion().tree)
	if len(back) != 3 || back[0].ID != leaves[0].ID || back[1].ID != terminalLeaf || back[2].ID != workspaceLeaf {
		t.Fatalf("coming back restored %+v, want the three leaves", back)
	}
	if back[1].Kind != worklayout.PaneKindTerminal || a.paneRegion().terminals[terminalLeaf] != terminalID {
		t.Fatalf("the restored terminal leaf = %+v, terminal %q", back[1], a.paneRegion().terminals[terminalLeaf])
	}
	state := a.leafWorkspaces[workspaceLeaf]
	if state == nil {
		t.Fatal("the restored workspace leaf has no workbench state")
	}
	if tabs, active := state.Tabs(); len(tabs) != 2 || tabs[0].Kind != "files" || tabs[1].Kind != "history" || active != 1 {
		t.Fatalf("the restored workspace leaf tabs = %+v active %d", tabs, active)
	}
	// A fresh window reads the same saved layout: a restart restores all three
	// kinds, the terminal view and the workspace tabs included.
	fresh, err := NewWithOptions(a.service, Options{KeepServiceOpen: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fresh.Close)
	fresh.selectSession(firstID)
	fresh.apply(desktopSnapshot(t, a.service, firstID))
	fresh.loadPaneLayout(projectID, true)
	ftt := ui.NewTester(fresh.View, 1900, 880)
	ftt.Frame()
	restored := worklayout.Leaves(fresh.paneRegion().tree)
	if len(restored) != 3 || restored[1].Kind != worklayout.PaneKindTerminal || restored[2].Kind != worklayout.PaneKindWorkspace {
		t.Fatalf("the restarted window restored %+v", restored)
	}
	if fresh.paneRegion().terminals[restored[1].ID] != terminalID {
		t.Fatalf("the restarted window's terminal leaf shows %q", fresh.paneRegion().terminals[restored[1].ID])
	}
	terminalState := fresh.leafWorkspaces[restored[1].ID]
	if terminalState == nil || terminalState.TabCount() != 1 {
		t.Fatalf("the restarted terminal leaf has no terminal surface: %+v", terminalState)
	}
	freshState := fresh.leafWorkspaces[restored[2].ID]
	if freshState == nil {
		t.Fatal("the restarted workspace leaf has no workbench state")
	}
	if tabs, active := freshState.Tabs(); len(tabs) != 2 || tabs[0].Kind != "files" || tabs[1].Kind != "history" || active != 1 {
		t.Fatalf("the restarted workspace leaf tabs = %+v active %d", tabs, active)
	}
	// Deleting the project takes the layout with it.
	fresh.prunePaneLayouts(nil)
	if _, ok := fresh.state.Settings.WorkspaceLayouts[projectID]; ok {
		t.Fatal("deleting the project kept its layout")
	}
}
