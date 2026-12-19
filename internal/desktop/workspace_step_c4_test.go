package desktop

import (
	"reflect"
	"testing"

	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// A tab the destination cannot take stays in its source workspace: the drop
// opens no empty leaf, leaves the focus where it was, writes no layout and
// leaves no half step on the undo stack (sections 9, 11 and 15.1).
func TestRefusedTabDropLeavesNoEmptyLeaf(t *testing.T) {
	a := fileProjectApp(t)
	projectID := a.projectID
	secondID := a.state.Sessions[1].ID
	a.sidebar, a.right, a.files = false, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenFile(a.projectID + ":internal/layout.go")
	a.workspace.OpenSession(secondID)
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	if a.workspace.ActiveKind() != "session" {
		t.Fatalf("fixture right workspace active = %q, want the side chat tab", a.workspace.ActiveKind())
	}
	title := a.workspace.ActiveTitle()
	beforeActive := a.paneRegion().active
	beforeSaved, beforeHadSaved := a.savedPaneLayout(projectID)
	beforeTabs, beforeTabActive := a.workspace.Tabs()
	beforeUndo := len(a.paneUndo)
	area := conversationAreaBox(t, tt)
	to := ui.Point{X: area.X + area.W/5, Y: area.Center().Y}
	from := tabCenter(t, tt, title)
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	got := worklayout.Leaves(a.paneRegion().tree)
	if len(got) != 1 || got[0].ID != "conversation-1" {
		t.Fatalf("the refused drop left %+v, want the single conversation leaf", got)
	}
	if a.paneRegion().active != beforeActive {
		t.Fatalf("the refused drop moved the focus to %q, want %q", a.paneRegion().active, beforeActive)
	}
	if len(a.leafWorkspaces) != 0 {
		t.Fatalf("the refused drop kept leaf workbenches: %+v", a.leafWorkspaces)
	}
	if len(a.paneUndo) != beforeUndo {
		t.Fatalf("the refused drop left %d undo steps, want %d", len(a.paneUndo), beforeUndo)
	}
	saved, hadSaved := a.savedPaneLayout(projectID)
	if hadSaved != beforeHadSaved || !reflect.DeepEqual(saved, beforeSaved) {
		t.Fatalf("the refused drop changed the saved layout: %+v (saved=%v), want %+v (saved=%v)", saved, hadSaved, beforeSaved, beforeHadSaved)
	}
	afterTabs, afterTabActive := a.workspace.Tabs()
	if !reflect.DeepEqual(afterTabs, beforeTabs) || afterTabActive != beforeTabActive {
		t.Fatalf("the refused drop changed the right workspace: tabs=%+v active=%d, want %+v active %d", afterTabs, afterTabActive, beforeTabs, beforeTabActive)
	}
	if !a.workspace.HoldsTab("session", secondID) {
		t.Fatalf("the refused drop lost the source tab: tabs=%+v", workspaceTabs(a.workspace))
	}
}

// A tab the snapshot cannot reopen opens no empty leaf either: the fresh leaf
// is refused and the layout stays as it was (sections 9 and 15.1).
func TestReopeningANonReopenableTabOpensNoEmptyLeaf(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	secondID := a.state.Sessions[1].ID
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	beforeSaved, beforeHadSaved := a.savedPaneLayout(projectID)
	beforeUndo := len(a.paneUndo)
	if _, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "session", ID: secondID}); ok {
		t.Fatal("a tab no snapshot can reopen opened a workspace leaf")
	}
	tt.Frame()
	got := worklayout.Leaves(a.paneRegion().tree)
	if len(got) != 1 || got[0].ID != "conversation-1" {
		t.Fatalf("the refused reopen left %+v, want the single conversation leaf", got)
	}
	if a.paneRegion().active != "conversation-1" {
		t.Fatalf("the refused reopen moved the focus to %q", a.paneRegion().active)
	}
	if len(a.leafWorkspaces) != 0 {
		t.Fatalf("the refused reopen kept leaf workbenches: %+v", a.leafWorkspaces)
	}
	if len(a.paneUndo) != beforeUndo {
		t.Fatalf("the refused reopen left %d undo steps, want %d", len(a.paneUndo), beforeUndo)
	}
	saved, hadSaved := a.savedPaneLayout(projectID)
	if hadSaved != beforeHadSaved || !reflect.DeepEqual(saved, beforeSaved) {
		t.Fatalf("the refused reopen changed the saved layout: %+v (saved=%v), want %+v (saved=%v)", saved, hadSaved, beforeSaved, beforeHadSaved)
	}
}

// Undoing a drag returns only the tab the released leaf holds: a tab the user
// closed since stays closed and a tab opened after the snapshot stays open
// (sections 9 and 11).
func TestUndoReturnsDraggedOutTabWithoutReopeningClosedOrDroppingNewTabs(t *testing.T) {
	a := fileProjectApp(t)
	a.sidebar, a.right, a.files = false, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenFile(a.projectID + ":internal/layout.go")
	a.workspace.OpenFile(a.projectID + ":internal/theme.go")
	tt := ui.NewTester(a.View, 1800, 880)
	tt.Frame()
	area := conversationAreaBox(t, tt)
	to := ui.Point{X: area.X + area.W/5, Y: area.Center().Y}
	from := tabCenter(t, tt, "layout.go")
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	var moved worklayout.PaneID
	for _, leaf := range leaves {
		if leaf.Kind == worklayout.PaneKindWorkspace {
			moved = leaf.ID
		}
	}
	if len(leaves) != 2 || moved == "" {
		t.Fatalf("the drop left %+v, want a workspace leaf beside the conversation", leaves)
	}
	if !a.leafWorkspaces[moved].HoldsTab("file", a.projectID+":internal/layout.go") {
		t.Fatalf("the moved leaf tabs = %+v, want layout.go", workspaceTabs(a.leafWorkspaces[moved]))
	}
	// Since the snapshot: close the tab it still names (theme.go) and open a
	// tab it never named (changes).
	if tabs, active := a.workspace.Tabs(); len(tabs) != 1 || tabs[active].ID != a.projectID+":internal/theme.go" {
		t.Fatalf("fixture right tabs = %+v active %d, want theme.go alone", tabs, active)
	}
	a.workspace.CloseActive()
	tt.Frame()
	if a.workspace.TabCount() != 0 {
		t.Fatalf("fixture did not close the right tab: %+v", workspaceTabs(a.workspace))
	}
	a.workspace.OpenSurface("changes")
	tt.Frame()
	if !a.workspace.HoldsTab("changes", "changes") {
		t.Fatalf("fixture right tabs = %+v, want the new changes tab", workspaceTabs(a.workspace))
	}
	if !a.undoPaneLayout(nil) {
		t.Fatal("undo reported no step to take")
	}
	tt.Frame()
	if got := worklayout.Leaves(a.paneRegion().tree); len(got) != 1 || got[0].ID != "conversation-1" {
		t.Fatalf("undo restored %+v, want the single conversation leaf", got)
	}
	if a.leafWorkspaces[moved] != nil {
		t.Fatal("undo kept the removed leaf's workbench state")
	}
	if !a.workspace.HoldsTab("file", a.projectID+":internal/layout.go") {
		t.Fatalf("undo lost the tab the drag moved out: tabs=%+v", workspaceTabs(a.workspace))
	}
	if a.workspace.HoldsTab("file", a.projectID+":internal/theme.go") {
		t.Fatalf("undo reopened the tab the user closed: tabs=%+v", workspaceTabs(a.workspace))
	}
	if !a.workspace.HoldsTab("changes", "changes") {
		t.Fatalf("undo dropped the tab opened after the snapshot: tabs=%+v", workspaceTabs(a.workspace))
	}
}
