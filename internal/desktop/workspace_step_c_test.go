package desktop

import (
	"math"
	"testing"

	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// tabCenter is the center of one workspace tab chip by its accessible name.
func tabCenter(t *testing.T, tt *ui.Tester, name string) ui.Point {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleTab, name)
	if !ok {
		var tabs []string
		for _, candidate := range tt.AccessAll() {
			if candidate.Role == ui.RoleTab {
				tabs = append(tabs, candidate.Name)
			}
		}
		t.Fatalf("no tab chip %q among %v", name, tabs)
	}
	return info.Bounds.Center()
}

// paneSeamHandleAt finds the shell seam handle of one column boundary.
func paneSeamHandleAt(a *App, key string) (ui.Rect, bool) {
	for _, seam := range a.liveSeams() {
		if seam.Key != key {
			continue
		}
		if box, ok := seamHandleHit(a.shellViewport(), worklayout.HandleSegment(seam.Line, seam.Crossings)); ok {
			return box, true
		}
	}
	return ui.Rect{}, false
}

// shellHasDivider reports whether any shell seam handle shows.
func shellHasDivider(tt *ui.Tester) bool {
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleSplitter && info.Name == "Divider" {
			return true
		}
	}
	return false
}

// The terminal surface inside a leaf keeps the size it had when a seam drag
// began: a preview moves the leaf box every frame while the content stays
// settled, and the release is the one moment it reflows (section 4). The text
// inside the terminal's workbench sits at the settled content's center, so its
// distance from the leaf box is the rendered content width's fingerprint.
func TestTerminalLeafContentStaysSettledDuringSeamDrags(t *testing.T) {
	t.Run("conversation seam", func(t *testing.T) {
		a := testApp(t)
		terminalID := addDesktopTerminal(t, a)
		a.sidebar, a.right, a.files = false, false, false
		a.selectSession(a.state.Sessions[0].ID)
		tt := ui.NewTester(a.View, 2000, 900)
		tt.Frame()
		terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID)
		if !ok {
			t.Fatal("the terminal leaf did not open")
		}
		tt.Frame()
		contentOffset := func() float32 {
			text, ok := tt.Find("Unable to open terminal")
			if !ok {
				t.Fatalf("terminal surface missing among %v", tt.Texts())
			}
			return text.X - float32(paneLeafBox(a, terminalLeaf).X)
		}
		base := contentOffset()
		divider, ok := tt.Find("Conversation divider")
		if !ok {
			t.Fatal("conversation seam missing")
		}
		start := divider.Center()
		tt.Press(start, 0)
		for i := 1; i <= 3; i++ {
			tt.MoveTo(ui.Point{X: start.X - float32(30*i), Y: start.Y})
			tt.Frame()
			if got := contentOffset(); math.Abs(float64(got-base)) > .75 {
				t.Fatalf("step %d: terminal content reflowed during the preview: offset %g, want settled %g", i, got, base)
			}
		}
		tt.Release(ui.Point{X: start.X - 90, Y: start.Y})
		tt.Frame()
		if got := contentOffset(); math.Abs(float64(got-base)) <= .75 {
			t.Fatalf("the release did not reflow the terminal surface: offset %g stayed at %g", got, base)
		}
	})

	t.Run("shell seam", func(t *testing.T) {
		a := testApp(t)
		terminalID := addDesktopTerminal(t, a)
		a.sidebar, a.right, a.files = true, false, false
		a.sidebarWidth = 250
		a.selectSession(a.state.Sessions[0].ID)
		tt := ui.NewTester(a.View, 2000, 900)
		tt.Frame()
		terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID)
		if !ok {
			t.Fatal("the terminal leaf did not open")
		}
		tt.Frame()
		contentOffset := func() float32 {
			text, ok := tt.Find("Unable to open terminal")
			if !ok {
				t.Fatalf("terminal surface missing among %v", tt.Texts())
			}
			return text.X - float32(paneLeafBox(a, terminalLeaf).X)
		}
		base := contentOffset()
		handle, ok := paneSeamHandleAt(a, string(columnChat))
		if !ok {
			t.Fatal("the sidebar seam has no handle")
		}
		at := handle.Center()
		tt.Press(at, 0)
		for i := 1; i <= 3; i++ {
			tt.MoveTo(ui.Point{X: at.X + float32(25*i), Y: at.Y})
			tt.Frame()
			if got := contentOffset(); math.Abs(float64(got-base)) > .75 {
				t.Fatalf("step %d: the shell preview reflowed the terminal leaf content: offset %g, want settled %g", i, got, base)
			}
		}
		tt.Release(ui.Point{X: at.X + 75, Y: at.Y})
		tt.Frame()
		if got := contentOffset(); math.Abs(float64(got-base)) <= .75 {
			t.Fatalf("the release did not reveal the committed width: offset %g stayed at %g", got, base)
		}
	})
}

// Switching to a project whose saved layout had a terminal or workspace leaf
// active never keeps the previous project's conversation selected: the layout's
// own conversation leaf (or its canvas) is selected instead (section 9).
func TestProjectSwitchFromNonConversationLeafSelectsItsOwnConversation(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondProjectID := addDesktopProject(t, a)
	otherID := addDesktopSession(t, a, secondProjectID, "Other conversation")
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(firstID)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	workspaceLeaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "files", ID: "files"})
	if !ok {
		t.Fatal("the workspace leaf did not open")
	}
	tt.Frame()
	if a.paneRegion().active != workspaceLeaf {
		t.Fatalf("fixture active leaf = %q, want the workspace leaf", a.paneRegion().active)
	}
	a.selectComposerProject(projectBy(t, a, secondProjectID))
	tt.Frame()
	a.selectSession(otherID)
	tt.Frame()
	if a.projectID != secondProjectID || a.sessionID != otherID {
		t.Fatalf("fixture landed on %q/%q, want gcode/chat-6", a.projectID, a.sessionID)
	}
	a.selectComposerProject(projectBy(t, a, projectID))
	tt.Frame()
	if a.projectID != projectID {
		t.Fatalf("returning landed on project %q", a.projectID)
	}
	if a.paneRegion().active != workspaceLeaf {
		t.Fatalf("returning active leaf = %q, want the saved workspace leaf %q", a.paneRegion().active, workspaceLeaf)
	}
	if a.sessionID != firstID {
		t.Fatalf("selecting the project left session %q selected, want fieldnotes' chat-0", a.sessionID)
	}
}

// Leaf workbench states belong to one project's layout: loading another
// project rebuilds them from that project's saved tabs instead of keeping a
// same-ID leaf's old state, and the two projects' saved layouts stay apart.
func TestLeafWorkspacesDoNotCrossProjectsByPaneID(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondProjectID := addDesktopProject(t, a)
	otherID := addDesktopSession(t, a, secondProjectID, "Other conversation")
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(firstID)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	workspaceLeaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "files", ID: "files"})
	if !ok {
		t.Fatal("fieldnotes workspace leaf did not open")
	}
	tt.Frame()
	if tabs, _ := a.leafWorkspaces[workspaceLeaf].Tabs(); len(tabs) != 1 || tabs[0].Kind != "files" {
		t.Fatalf("fieldnotes workspace tabs = %+v, want files", tabs)
	}
	a.selectComposerProject(projectBy(t, a, secondProjectID))
	tt.Frame()
	a.selectSession(otherID)
	tt.Frame()
	gcodeLeaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "history", ID: "history"})
	if !ok {
		t.Fatal("gcode workspace leaf did not open")
	}
	tt.Frame()
	if gcodeLeaf != workspaceLeaf {
		t.Fatalf("fixture gcode leaf = %q, expected the shared pane ID %q", gcodeLeaf, workspaceLeaf)
	}
	if tabs, _ := a.leafWorkspaces[gcodeLeaf].Tabs(); len(tabs) != 1 || tabs[0].Kind != "history" {
		t.Fatalf("gcode workspace tabs = %+v, want history", tabs)
	}
	a.selectComposerProject(projectBy(t, a, projectID))
	tt.Frame()
	if tabs, _ := a.leafWorkspaces[workspaceLeaf].Tabs(); len(tabs) != 1 || tabs[0].Kind != "files" {
		t.Fatalf("fieldnotes restored tabs = %+v, want its own files tab", tabs)
	}
	state := a.leafWorkspaces[workspaceLeaf]
	state.OpenSurface("changes")
	tt.Frame()
	if tabs, _ := state.Tabs(); len(tabs) != 2 || tabs[0].Kind != "files" || tabs[1].Kind != "changes" {
		t.Fatalf("fieldnotes tabs after opening changes = %+v", tabs)
	}
	gcodeSaved, ok := a.state.Settings.WorkspaceLayouts[secondProjectID]
	if !ok {
		t.Fatal("gcode saved layout missing")
	}
	_, layout, ok := decodePaneLayout(gcodeSaved.Root)
	if !ok {
		t.Fatalf("gcode saved layout does not decode: %+v", gcodeSaved)
	}
	if tabs := layout.workspaces[gcodeLeaf].tabs; len(tabs) != 1 || tabs[0].Kind != "history" {
		t.Fatalf("gcode saved workspace tabs = %+v, want its history tab untouched", tabs)
	}
	a.selectComposerProject(projectBy(t, a, secondProjectID))
	tt.Frame()
	if tabs, _ := a.leafWorkspaces[gcodeLeaf].Tabs(); len(tabs) != 1 || tabs[0].Kind != "history" {
		t.Fatalf("gcode restored tabs = %+v, want history", tabs)
	}
}

// The right-column workspace reports tab drags the same way leaf workspaces
// do, so the shell seam handles step aside while one of its tabs travels
// (sections 4 and 7).
func TestRightWorkspaceTabDragYieldsSeamHandles(t *testing.T) {
	a := testApp(t)
	a.sidebar, a.right, a.files = true, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenSurface("files")
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	if !shellHasDivider(tt) {
		t.Fatal("fixture shows no shell seam handle")
	}
	from := tabCenter(t, tt, "Files")
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(ui.Point{X: from.X + 40, Y: from.Y + 40})
	tt.Frame()
	if !a.tabDragActive() || !a.seamPayloadActive() {
		t.Fatalf("a right-workspace tab drag was not reported: tab=%v payload=%v", a.tabDragActive(), a.seamPayloadActive())
	}
	if shellHasDivider(tt) {
		t.Fatal("the shell seam handles stayed visible during a right-workspace tab drag")
	}
	tt.Release(ui.Point{X: from.X + 40, Y: from.Y + 40})
	tt.Frame()
	if a.tabDragActive() || a.seamPayloadActive() {
		t.Fatalf("the right-workspace tab drag stayed in flight: tab=%v payload=%v", a.tabDragActive(), a.seamPayloadActive())
	}
	if !shellHasDivider(tt) {
		t.Fatal("the shell seam handles did not return after the drag")
	}
}

// Closing the only conversation leaf leaves the selected conversation pickable
// again: pressing its sidebar row (or selecting it again) puts it back into a
// leaf instead of silently doing nothing (section 9).
func TestSelectingASessionWhoseLeafWasClosedReopensIt(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	firstID := a.state.Sessions[0].ID
	a.sidebar, a.right, a.files = true, false, false
	a.selectSession(firstID)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	if _, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID); !ok {
		t.Fatal("terminal leaf did not open")
	}
	tt.Frame()
	a.activatePane("conversation-1")
	tt.Frame()
	a.closePane("conversation-1")
	tt.Frame()
	if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 1 || leaves[0].Kind != worklayout.PaneKindTerminal {
		t.Fatalf("closing the conversation leaf left %+v", leaves)
	}
	if a.paneRegion().active != "terminal-1" || a.sessionID != firstID {
		t.Fatalf("after close active=%q session=%q", a.paneRegion().active, a.sessionID)
	}
	reread, _ := a.sessionByID(firstID)
	if err := tt.Click(reread.Title); err != nil {
		t.Fatalf("clicking the selected row: %v", err)
	}
	tt.Frame()
	active := a.paneRegion().active
	if active == "terminal-1" || a.paneSession(active) != firstID {
		t.Fatalf("clicking the selected session left active leaf %q showing %q, want a leaf showing chat-0", active, a.paneSession(active))
	}
	if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 2 {
		t.Fatalf("reopening the closed conversation left %d leaves, want the terminal and the conversation", len(leaves))
	}
}

// Selecting a conversation when no conversation leaf is left and the column
// cannot fit a split replaces the region as one undone and saved change: the
// terminal and workspace leaves it displaced come back with undo instead of
// silently disappearing (sections 9 and 11).
func TestNoRoomConversationFallbackIsUndoableAndSaved(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(firstID)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID)
	if !ok {
		t.Fatal("terminal leaf did not open")
	}
	tt.Frame()
	a.activatePane("conversation-1")
	a.closePane("conversation-1")
	tt.Frame()
	tt.Resize(820, 900)
	tt.Frame()
	before := len(a.paneUndo)
	a.selectSession(firstID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 1 || leaves[0].Kind != worklayout.PaneKindSession || a.paneSession(leaves[0].ID) != firstID {
		t.Fatalf("the fallback region = %+v, want the single chat-0 conversation leaf", leaves)
	}
	if len(a.paneUndo) != before+1 {
		t.Fatalf("the fallback left %d undo steps, want one more than %d", len(a.paneUndo), before)
	}
	saved, ok := a.state.Settings.WorkspaceLayouts[projectID]
	if !ok {
		t.Fatal("the fallback layout was not saved")
	}
	if _, _, ok := decodePaneLayout(saved.Root); !ok {
		t.Fatal("the saved fallback layout does not decode")
	}
	if !a.undoPaneLayout(nil) {
		t.Fatal("undo could not restore the replaced leaves")
	}
	tt.Frame()
	restored := worklayout.Leaves(a.paneRegion().tree)
	if len(restored) != 1 || restored[0].ID != terminalLeaf {
		t.Fatalf("undo restored %+v, want the terminal leaf %q", restored, terminalLeaf)
	}
	if a.paneRegion().terminals[terminalLeaf] != terminalID || a.leafWorkspaces[terminalLeaf] == nil {
		t.Fatal("undo lost the terminal leaf's payload or workbench state")
	}
}

// Pulling a workspace tab to a leaf edge moves it out of the workspace that
// held it: the source tab list no longer carries it and the new leaf shows it.
func TestWorkspaceTabDragMovesTheTabOutOfItsSource(t *testing.T) {
	a, tt, terminalID := terminalWorkspaceApp(t)
	a.workspace.OpenSurface("files")
	tt.Frame()
	if !a.workspace.HoldsTab("files", "files") || a.workspace.TabCount() != 2 {
		t.Fatalf("fixture right workspace tabs = %d, want terminal and files", a.workspace.TabCount())
	}
	if a.paneRegion().active != "conversation-1" {
		a.activatePane("conversation-1")
		tt.Frame()
	}
	area := conversationAreaBox(t, tt)
	to := ui.Point{X: area.X + area.W/5, Y: area.Center().Y}
	from := tabCenter(t, tt, "Files")
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 || leaves[0].Kind != worklayout.PaneKindWorkspace {
		t.Fatalf("the drop left %+v, want a workspace leaf beside the conversation", leaves)
	}
	if a.workspace.HoldsTab("files", "files") {
		t.Fatal("the source workspace kept the dragged tab: the drop copied it instead of moving it")
	}
	if !a.workspace.HoldsTab("terminal", terminalID) {
		t.Fatal("moving the files tab took the source's terminal tab with it")
	}
	if tabs, _ := a.leafWorkspaces[leaves[0].ID].Tabs(); len(tabs) != 1 || tabs[0].Kind != "files" {
		t.Fatalf("the new workspace leaf tabs = %+v, want the moved files tab", tabs)
	}
}

// One terminal opens at most one view: a workspace that would show a terminal
// already in another leaf is refused and the leaf that holds it takes the
// focus instead (section 9).
func TestOneTerminalShowsInOneWorkspace(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	firstID := a.state.Sessions[0].ID
	a.sidebar, a.right, a.files = false, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(firstID)
	a.workspace.OpenSurface("terminal")
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	if !a.workspace.ShowsTerminal(terminalID) {
		t.Fatal("fixture right workspace did not open the terminal")
	}
	leaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{})
	if !ok {
		t.Fatal("workspace leaf did not open")
	}
	tt.Frame()
	state := a.leafWorkspaces[leaf]
	state.OpenSurface("terminal")
	tt.Frame()
	if state.ShowsTerminal(terminalID) {
		t.Fatal("a second workspace opened a view of a terminal already shown")
	}
	if state.TabCount() != 0 {
		t.Fatalf("the refused workspace leaf gained %d tabs", state.TabCount())
	}
	if !a.workspace.ShowsTerminal(terminalID) {
		t.Fatal("the right workspace lost its terminal view")
	}
	b := testApp(t)
	secondTerminalID := addDesktopTerminal(t, b)
	b.sidebar, b.right, b.files = false, false, false
	b.selectSession(b.state.Sessions[0].ID)
	bt := ui.NewTester(b.View, 1900, 900)
	bt.Frame()
	first, ok := b.openWorkspacePane(b.paneRegion().active, worklayout.SideRight, workbench.TabRef{})
	if !ok {
		t.Fatal("first workspace leaf did not open")
	}
	second, ok := b.openWorkspacePane(first, worklayout.SideRight, workbench.TabRef{})
	if !ok {
		t.Fatal("second workspace leaf did not open")
	}
	bt.Frame()
	b.leafWorkspaces[first].OpenSurface("terminal")
	bt.Frame()
	b.leafWorkspaces[second].OpenSurface("terminal")
	bt.Frame()
	if !b.leafWorkspaces[first].ShowsTerminal(secondTerminalID) || b.leafWorkspaces[second].ShowsTerminal(secondTerminalID) {
		t.Fatalf("terminal views: first=%v second=%v, want only the first", b.leafWorkspaces[first].ShowsTerminal(secondTerminalID), b.leafWorkspaces[second].ShowsTerminal(secondTerminalID))
	}
	if b.paneRegion().active != first {
		t.Fatalf("refusing the duplicate did not focus the holding leaf %q: active=%q", first, b.paneRegion().active)
	}
}

// A tab dragged from one workspace over another workspace's tab chip reaches
// the leaf under the pointer: the chip only reorders its own tabs, so the
// leaf's top band splits a new workspace leaf holding the dragged tab
// (sections 6 and 7).
func TestForeignTabDroppedOnAChipReachesTheLeaf(t *testing.T) {
	a := testApp(t)
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 2200, 900)
	tt.Frame()
	source, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "files", ID: "files"})
	if !ok {
		t.Fatal("source workspace leaf did not open")
	}
	target, ok := a.openWorkspacePane(source, worklayout.SideRight, workbench.TabRef{Kind: "changes", ID: "changes"})
	if !ok {
		t.Fatal("target workspace leaf did not open")
	}
	tt.Frame()
	from := tabCenter(t, tt, "Files")
	to := tabCenter(t, tt, "Changes")
	targetBox := paneLeafBox(a, target)
	if to.Y >= float32(targetBox.Y+targetBox.H/4) {
		t.Fatalf("fixture chip %+v is not in the target leaf's top band %+v", to, targetBox)
	}
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 4 {
		t.Fatalf("the drop on the chip left %d leaves, want the chip not to swallow it: %+v", len(leaves), leaves)
	}
	if tabs, _ := a.leafWorkspaces[source].Tabs(); len(tabs) != 0 {
		t.Fatalf("the source workspace kept the dragged tab: %+v", tabs)
	}
	if tabs, _ := a.leafWorkspaces[target].Tabs(); len(tabs) != 1 || tabs[0].Kind != "changes" {
		t.Fatalf("the target workspace lost its own tab: %+v", tabs)
	}
	moved := false
	for _, leaf := range leaves {
		if leaf.ID == source || leaf.ID == target || leaf.Kind != worklayout.PaneKindWorkspace {
			continue
		}
		if tabs, _ := a.leafWorkspaces[leaf.ID].Tabs(); len(tabs) == 1 && tabs[0].Kind == "files" {
			moved = true
		}
	}
	if !moved {
		t.Fatal("no new workspace leaf received the dragged files tab")
	}
}

// Every leaf header marks the active leaf with one shared shape, conversation
// leaves included (section 5).
func TestEveryLeafHeaderMarksTheActiveLeaf(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	for _, leaf := range leaves {
		title := a.paneTitle(a.sessionOfLeaf(leaf.ID), true)
		if _, ok := tt.Find(paneCloseName(title)); !ok {
			t.Fatalf("conversation leaf %q has no header", leaf.ID)
		}
	}
	activeMark := func() ui.Rect {
		t.Helper()
		box, ok := tt.AccessNamed("Active pane")
		if !ok {
			t.Fatalf("no active mark among %v", tt.Texts())
		}
		return box.Bounds
	}
	active := a.paneRegion().active
	mark := activeMark()
	if !insideLeaf(mark, paneLeafBox(a, active)) {
		t.Fatalf("active mark %+v is outside the active leaf %+v", mark, paneLeafBox(a, active))
	}
	for _, leaf := range leaves {
		if leaf.ID != active && insideLeaf(mark, paneLeafBox(a, leaf.ID)) {
			t.Fatalf("active mark %+v sits inside inactive leaf %q", mark, leaf.ID)
		}
	}
	other := leaves[0].ID
	if other == active {
		other = leaves[1].ID
	}
	a.activatePane(other)
	tt.Frame()
	if mark = activeMark(); !insideLeaf(mark, paneLeafBox(a, other)) {
		t.Fatalf("active mark %+v did not follow the focus to leaf %q %+v", mark, other, paneLeafBox(a, other))
	}
}
