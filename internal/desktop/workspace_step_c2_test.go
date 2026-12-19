package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// An empty terminal title is not the missing-terminal marker: a live terminal
// without a name still reads as a terminal, while a terminal the host no
// longer holds reads as missing.
func TestEmptyTerminalTitleIsNotMissing(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	next := contracts.CloneSnapshot(a.state)
	next.Settings.General.Language = "en"
	next.Terminals = []contracts.Terminal{{ID: "terminal-1", ProjectID: projectID, Title: "", Columns: 80, Rows: 24, Status: "idle"}}
	next.Revision++
	a.apply(next)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	if _, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, "terminal-1"); !ok {
		t.Fatal("terminal leaf did not open")
	}
	tt.Frame()
	if _, ok := tt.Find("Close terminal Terminal"); !ok {
		t.Fatalf("an empty-title terminal leaf has no named header among %v", tt.Texts())
	}
	if tt.HasText("Missing terminal") {
		t.Fatal("a live terminal with an empty title was drawn as missing")
	}
	next3 := contracts.CloneSnapshot(a.state)
	next3.Terminals = nil
	next3.Revision++
	a.apply(next3)
	tt.Frame()
	if !tt.HasText("Missing terminal") {
		t.Fatalf("an ended terminal lost the missing marker: %v", tt.Texts())
	}
}

// Rebuilding leaf workspaces for a new window keeps every leaf's tabs and
// active surface, attaching fresh workbench states to the window's service.
func TestRebuildLeafWorkspacesReopensEveryLeaf(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1900, 900)
	tt.Frame()
	terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID)
	if !ok {
		t.Fatal("terminal leaf did not open")
	}
	workspaceLeaf, ok := a.openWorkspacePane(terminalLeaf, worklayout.SideRight, workbench.TabRef{Kind: "files", ID: "files"})
	if !ok {
		t.Fatal("workspace leaf did not open")
	}
	tt.Frame()
	a.leafWorkspaces[workspaceLeaf].OpenSurface("changes")
	tt.Frame()
	oldWorkspace := a.leafWorkspaces[workspaceLeaf]
	oldTerminal := a.leafWorkspaces[terminalLeaf]
	a.rebuildLeafWorkspaces()
	tt.Frame()
	if a.leafWorkspaces[terminalLeaf] == nil || a.leafWorkspaces[terminalLeaf] == oldTerminal {
		t.Fatal("rebuilding did not give the terminal leaf a fresh state")
	}
	if tabs, _ := a.leafWorkspaces[terminalLeaf].Tabs(); len(tabs) != 1 || tabs[0].Kind != "terminal" {
		t.Fatalf("rebuilt terminal leaf tabs = %+v, want its terminal", tabs)
	}
	fresh := a.leafWorkspaces[workspaceLeaf]
	if fresh == nil || fresh == oldWorkspace {
		t.Fatal("rebuilding did not give the workspace leaf a fresh state")
	}
	if tabs, active := fresh.Tabs(); len(tabs) != 2 || tabs[0].Kind != "files" || tabs[1].Kind != "changes" || active != 1 {
		t.Fatalf("rebuilt workspace leaf tabs = %+v active %d, want files then changes on changes", tabs, active)
	}
	if len(worklayout.Leaves(a.paneRegion().tree)) != 3 {
		t.Fatalf("rebuilding changed the region: %+v", worklayout.Leaves(a.paneRegion().tree))
	}
}

// Switching a workspace leaf's active tab persists the saved layout's active
// tab index once the click is handled (sections 5 and 9).
func TestWorkspaceLeafTabClickPersistsActiveTab(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1900, 900)
	tt.Frame()
	leaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "files", ID: "files"})
	if !ok {
		t.Fatal("workspace leaf did not open")
	}
	a.leafWorkspaces[leaf].OpenSurface("changes")
	tt.Frame()
	a.leafWorkspaces[leaf].OpenSurface("files")
	tt.Frame()
	if _, active := a.leafWorkspaces[leaf].Tabs(); active != 0 {
		t.Fatalf("fixture active tab = %d, want files first", active)
	}
	tt.ClickAt(tabCenter(t, tt, "Changes"))
	tt.Frame()
	if _, active := a.leafWorkspaces[leaf].Tabs(); active != 1 {
		t.Fatalf("clicking the Changes tab left active tab %d, want 1", active)
	}
	saved, ok := a.state.Settings.WorkspaceLayouts[projectID]
	if !ok {
		t.Fatal("saved layout missing")
	}
	_, layout, ok := decodePaneLayout(saved.Root)
	if !ok {
		t.Fatalf("saved layout does not decode: %+v", saved)
	}
	if got := layout.workspaces[leaf].active; got != 1 {
		t.Fatalf("saved active workspace tab = %d, want the clicked 1", got)
	}
}

// Two regions drawing the same leaves are only the same arrangement when the
// workspace leaves carry the same tabs too.
func TestSamePaneArrangementComparesWorkspaceTabs(t *testing.T) {
	region := func() *workspaceRegion {
		return &workspaceRegion{
			tree:      &worklayout.Leaf{Kind: worklayout.PaneKindWorkspace, ID: "workspace-1"},
			sessions:  map[worklayout.PaneID]string{},
			terminals: map[worklayout.PaneID]string{},
		}
	}
	files := map[worklayout.PaneID]paneWorkspace{"workspace-1": {tabs: []workbench.TabRef{{Kind: "files", ID: "files"}}}}
	history := map[worklayout.PaneID]paneWorkspace{"workspace-1": {tabs: []workbench.TabRef{{Kind: "history", ID: "history"}}}}
	if !samePaneArrangement(region(), region(), files, files) {
		t.Fatal("identical regions with identical workspace tabs were treated as different")
	}
	if samePaneArrangement(region(), region(), files, history) {
		t.Fatal("regions with different workspace tabs were treated as the same arrangement")
	}
}
