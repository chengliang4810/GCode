package desktop

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// workspaceTabs is a workspace's tab list alone, for failure messages.
func workspaceTabs(state *workbench.State) []workbench.TabRef {
	tabs, _ := state.Tabs()
	return tabs
}

// enableWorkspaceAutosave turns autosave on for the window and the leaf states
// it already has, so an edit that has not reached its timer is pending.
func enableWorkspaceAutosave(a *App) {
	a.state.Settings.Files.Autosave = true
	a.workspace.Update(a.state)
	a.updateLeafWorkspaces(a.state)
}

// editWorkspaceTypes puts text into the code editor of file labeled name and
// checks the edit is waiting in the state's pending autosave.
func editWorkspaceTypes(t *testing.T, tt *ui.Tester, text, fileID, name string, state *workbench.State) {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleTextField, name)
	if !ok {
		t.Fatalf("no code editor for %q in the window", name)
	}
	tt.ClickAt(info.Bounds.Center())
	tt.Type(text)
	pending := state.PendingAutosaves()
	if len(pending) != 1 || pending[0].ID != fileID || !strings.Contains(pending[0].Text, text) {
		t.Fatalf("the edit did not reach the pending autosave: %+v", pending)
	}
}

// Undoing a file tab dragged out of the right-column workspace gives the
// workspace the tab, its open document and its unsaved edit back, and the
// restored document keeps taking edits (sections 9 and 11).
func TestUndoAfterDraggingOutRightWorkspaceFileKeepsTheEdit(t *testing.T) {
	a := fileProjectApp(t)
	a.sidebar, a.right, a.files = false, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenFile(a.projectID + ":internal/layout.go")
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	if !a.workspace.HoldsTab("file", a.projectID+":internal/layout.go") {
		t.Fatalf("fixture right workspace tabs = %+v, want the file tab", workspaceTabs(a.workspace))
	}
	enableWorkspaceAutosave(a)
	editWorkspaceTypes(t, tt, "X", a.projectID+":internal/layout.go", "layout.go", a.workspace)
	area := conversationAreaBox(t, tt)
	to := ui.Point{X: area.X + area.W/5, Y: area.Center().Y}
	from := tabCenter(t, tt, "layout.go")
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("the drop left %d leaves, want a workspace leaf beside the conversation: %+v", len(leaves), leaves)
	}
	var moved worklayout.PaneID
	for _, leaf := range leaves {
		if leaf.Kind == worklayout.PaneKindWorkspace {
			moved = leaf.ID
		}
	}
	if moved == "" {
		t.Fatalf("the drop opened no workspace leaf: %+v", leaves)
	}
	if a.workspace.HoldsTab("file", a.projectID+":internal/layout.go") {
		t.Fatal("the drag kept the file tab in the right workspace")
	}
	if pending := a.leafWorkspaces[moved].PendingAutosaves(); len(pending) != 1 || !strings.Contains(pending[0].Text, "X") {
		t.Fatalf("the moved leaf did not take the unsaved edit: %+v", pending)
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
		t.Fatalf("undo lost the file tab the drag moved out: tabs=%+v", workspaceTabs(a.workspace))
	}
	pending := a.workspace.PendingAutosaves()
	if len(pending) != 1 || pending[0].ID != a.projectID+":internal/layout.go" || !strings.Contains(pending[0].Text, "X") {
		t.Fatalf("undo lost the unsaved edit: %+v", pending)
	}
	editWorkspaceTypes(t, tt, "Y", a.projectID+":internal/layout.go", "layout.go", a.workspace)
	if pending := a.workspace.PendingAutosaves(); len(pending) != 1 || !strings.Contains(pending[0].Text, "X") || !strings.Contains(pending[0].Text, "Y") {
		t.Fatalf("editing the restored document lost text: %+v", pending)
	}
}

// Undoing a tab dragged out of a workspace leaf gives the leaf its tab back and
// releases the leaf the drag opened (sections 9 and 11).
func TestUndoAfterDraggingOutALeafTabRestoresTheSourceWorkspace(t *testing.T) {
	a := testApp(t)
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 2000, 900)
	tt.Frame()
	source, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "files", ID: "files"})
	if !ok {
		t.Fatal("the source workspace leaf did not open")
	}
	tt.Frame()
	if !a.leafWorkspaces[source].HoldsTab("files", "files") {
		t.Fatalf("fixture source tabs = %+v, want the files tab", workspaceTabs(a.leafWorkspaces[source]))
	}
	box := paneLeafBox(a, "conversation-1")
	to := ui.Point{X: float32(box.X + box.W/5), Y: float32(box.Y + box.H/2)}
	from := tabCenter(t, tt, "Files")
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	var moved worklayout.PaneID
	for _, leaf := range worklayout.Leaves(a.paneRegion().tree) {
		if leaf.Kind == worklayout.PaneKindWorkspace && leaf.ID != source {
			moved = leaf.ID
		}
	}
	if moved == "" {
		t.Fatalf("the drop left %+v, want a new workspace leaf", worklayout.Leaves(a.paneRegion().tree))
	}
	if a.leafWorkspaces[source].HoldsTab("files", "files") {
		t.Fatal("the drag kept the tab in its source workspace leaf")
	}
	if !a.undoPaneLayout(nil) {
		t.Fatal("undo reported no step to take")
	}
	tt.Frame()
	got := worklayout.Leaves(a.paneRegion().tree)
	if len(got) != 2 || got[0].ID != "conversation-1" || got[1].ID != source {
		t.Fatalf("undo restored %+v, want the conversation and the source workspace", got)
	}
	if a.leafWorkspaces[moved] != nil {
		t.Fatal("undo kept the removed leaf's workbench state")
	}
	if !a.leafWorkspaces[source].HoldsTab("files", "files") {
		t.Fatal("undo lost the tab the drag moved out of the workspace leaf")
	}
	if tabs, active := a.leafWorkspaces[source].Tabs(); len(tabs) != 1 || tabs[0].Kind != "files" || active != 0 {
		t.Fatalf("source leaf tabs after undo = %+v active %d, want the files tab", tabs, active)
	}
}

// Closing a workspace leaf whose editor edit has not reached its autosave
// timer hands the edit to the host instead of dropping it with the state
// (section 9).
func TestClosingAWorkspaceLeafFlushesItsUnsavedEdit(t *testing.T) {
	a := fileProjectApp(t)
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1900, 900)
	tt.Frame()
	leaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "file", ID: a.projectID + ":internal/layout.go"})
	if !ok {
		t.Fatal("the workspace leaf did not open")
	}
	tt.Frame()
	enableWorkspaceAutosave(a)
	editWorkspaceTypes(t, tt, "Q", a.projectID+":internal/layout.go", "layout.go", a.leafWorkspaces[leaf])
	path := filepath.Join(a.state.Projects[0].Path, "internal", "layout.go")
	a.closePane(leaf)
	tt.Frame()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "Q") != 1 {
		t.Fatalf("saved contents = %q", data)
	}
}

// Switching projects flushes the edit a workspace leaf had not autosaved yet
// before the leaf states of the project being left are rebuilt (section 9).
func TestProjectSwitchFlushesTheLeafsUnsavedEdit(t *testing.T) {
	a := fileProjectApp(t)
	firstID := a.state.Sessions[0].ID
	secondProjectID := addDesktopProject(t, a)
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(firstID)
	tt := ui.NewTester(a.View, 1900, 900)
	tt.Frame()
	leaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "file", ID: a.projectID + ":internal/layout.go"})
	if !ok {
		t.Fatal("the workspace leaf did not open")
	}
	tt.Frame()
	enableWorkspaceAutosave(a)
	editWorkspaceTypes(t, tt, "K", a.projectID+":internal/layout.go", "layout.go", a.leafWorkspaces[leaf])
	path := filepath.Join(a.state.Projects[0].Path, "internal", "layout.go")
	a.selectComposerProject(projectBy(t, a, secondProjectID))
	tt.Frame()
	if a.projectID != secondProjectID {
		t.Fatalf("the switch landed on %q, want gcode", a.projectID)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "K") != 1 {
		t.Fatalf("saved contents = %q", data)
	}
}

func TestSidebarDragReflowsConversationWhileHeld(t *testing.T) {
	const sidebar = 250
	for _, tc := range []struct {
		name  string
		width float32
		moves []float32
	}{
		{"1600", 1600, []float32{20, 60, 40}},
		{"900", 900, []float32{20, 60, 40}},
		{"900-boundary", 900, []float32{53, 54, 60}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.sidebar, a.right, a.files = true, false, false
			a.sidebarWidth = sidebar
			a.expanded["session-info-user"] = true
			a.selectSession(a.state.Sessions[0].ID)
			tt := ui.NewTester(a.View, 1600, 880)
			defer tt.Close()
			if tc.width == 900 {
				a.openSessionBeside(a.state.Sessions[1].ID)
				tt.Frame()
				tt.Resize(tc.width, 880)
				if a.splitPanesVisible() {
					t.Fatal("expected only the active leaf at narrow width")
				}
			}
			start := conversationAreaBox(t, tt)
			before := a.composerSurface
			measure := func(dx float32) ui.Rect {
				t.Helper()
				chat := conversationAreaBox(t, tt)
				got := a.composerSurface
				if chat.X != sidebar+dx || chat.W != start.W-dx || a.conversationViewport != chat ||
					got.Center().X != chat.Center().X || got.Y+got.H != before.Y+before.H || a.splitPanesVisible() {
					t.Fatalf("dx=%g chat=%+v viewport=%+v composer=%+v, before=%+v", dx, chat, a.conversationViewport, got, before)
				}
				return got
			}

			// Rebuild at each width without a drag, ending back at the starting width.
			rest := make(map[float32]ui.Rect)
			for _, dx := range append(tc.moves, 0) {
				a.sidebarWidth = sidebar + dx
				a.refreshPanelLayout()
				tt.Frame()
				tt.Advance(composerResizeSettle)
				got := measure(dx)
				// At 900, the compact capacity crosses 200 between dx=53 and dx=54.
				wantHeight := composerCompactHeight
				if tc.width == 900 && dx >= 54 {
					wantHeight = 104
				}
				if got.H != wantHeight {
					t.Fatalf("dx=%g settled composer=%+v, want height %g", dx, got, wantHeight)
				}
				rest[dx] = got
			}
			handle, ok := paneSeamHandleAt(a, string(columnChat))
			if !ok || handle.Center().X != sidebar || rest[0] != before {
				t.Fatalf("unexpected drag origin: divider=%+v composer=%+v, before=%+v", handle, rest[0], before)
			}
			at := handle.Center()
			tt.Press(at, 0)
			held := measure(0)
			if held != before {
				t.Fatalf("composer jumped on press: %+v -> %+v", before, held)
			}
			for _, dx := range tc.moves {
				tt.MoveTo(ui.Point{X: at.X + dx, Y: at.Y})
				want := rest[dx]
				// Narrowing expands immediately. Reversing holds the expanded row until resize settles.
				if held.H > want.H {
					want.Y, want.H = held.Y, held.H
				}
				held = measure(dx)
				if held != want {
					t.Fatalf("dx=%g held composer=%+v, want %+v (settled %+v)", dx, held, want, rest[dx])
				}
			}
			last := tc.moves[len(tc.moves)-1]
			tt.Release(ui.Point{X: at.X + last, Y: at.Y})
			if got := measure(last); got != held {
				t.Fatalf("composer jumped on release: %+v -> %+v", held, got)
			}
			tt.MoveTo(at)
			if got := measure(last); got != held {
				t.Fatalf("composer moved with the released pointer: %+v -> %+v", held, got)
			}
			tt.Advance(composerResizeSettle)
			if got := measure(last); got != rest[last] {
				t.Fatalf("dx=%g after settling: composer=%+v, want %+v", last, got, rest[last])
			}
		})
	}
}

func TestOuterSeamPreservesSplitMinimumWhileHeld(t *testing.T) {
	a, tt, _ := splitTestApp(t)
	defer tt.Close()
	a.workspace.OpenSurface("changes")
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("draft")
	divider, ok := paneSeamHandleAt(a, string(columnRight))
	if !ok || conversationSeamCount(tt) != 1 {
		t.Fatal("expected a split and the tools pane")
	}
	at := divider.Center()
	tt.Press(at, 0)
	const limit = 2*worklayout.SessionMinWidth + design.WorkspaceGap
	left := conversationAreaBox(t, tt).X
	for _, x := range []float32{limit, limit - 1, limit + 40, limit - 20} {
		tt.MoveTo(ui.Point{X: left + x + design.WorkspaceGap/2, Y: at.Y})
		chat := conversationAreaBox(t, tt)
		want := max(x, limit)
		if chat.W != want || a.conversationViewport.W != (want-design.WorkspaceGap)/2 || conversationSeamCount(tt) != 1 || a.draft != "draft" {
			t.Fatalf("drag to %g: chat=%+v viewport=%+v seams=%d draft=%q", x, chat, a.conversationViewport, conversationSeamCount(tt), a.draft)
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(at)
	if conversationSeamCount(tt) != 1 || a.conversationViewport.W != (at.X-left-design.WorkspaceGap*1.5)/2 || a.draft != "draft" {
		t.Fatal("Escape did not restore both panes and the draft")
	}
}

func TestSplitEditorReflowsWhileHeld(t *testing.T) {
	for _, tc := range []struct {
		name string
		side worklayout.Side
	}{{"right", worklayout.SideRight}, {"bottom", worklayout.SideBottom}} {
		t.Run(tc.name, func(t *testing.T) {
			a := fileProjectApp(t)
			a.sidebar, a.right, a.files = false, false, false
			a.selectSession(a.state.Sessions[0].ID)
			tt := ui.NewTester(a.View, 1600, 1000)
			defer tt.Close()
			session := a.paneRegion().active
			if _, ok := a.openWorkspacePane(session, tc.side, workbench.TabRef{Kind: "file", ID: a.projectID + ":internal/layout.go"}); !ok {
				t.Fatal("editor did not open")
			}
			a.activatePane(session)
			tt.Frame()
			editor := func() ui.Rect {
				t.Helper()
				info, ok := tt.AccessByRole(ui.RoleTextField, "layout.go")
				if !ok {
					t.Fatal("editor missing")
				}
				return info.Bounds
			}
			handle, ok := tt.Find("Conversation divider")
			if !ok {
				t.Fatal("missing divider")
			}
			start := handle.Center()
			before, chat := editor(), a.conversationViewport
			tt.Press(start, 0)
			var at ui.Point
			for _, delta := range []float32{40, 80, -20} {
				at = start
				dx, dy := delta, float32(0)
				if tc.side == worklayout.SideBottom {
					dx, dy = 0, delta
				}
				at.X += dx
				at.Y += dy
				tt.MoveTo(at)
				got, viewport := editor(), a.conversationViewport
				if got.W != before.W-dx || got.H != before.H-dy || viewport.W != chat.W+dx || viewport.H != chat.H+dy {
					t.Fatalf("step %g: editor %+v -> %+v, chat %+v -> %+v", delta, before, got, chat, viewport)
				}
			}
			last := editor()
			tt.Release(at)
			if got := editor(); got != last {
				t.Fatalf("release moved editor: %+v -> %+v", last, got)
			}
		})
	}
}

// Switching to a project whose layout holds only terminal or workspace leaves
// keeps those leaves: the canvas selection updates without opening a
// conversation leaf, the saved active leaf stays, and switching again and
// again never grows the layout (section 9).
func TestProjectWithOnlyTerminalLeafKeepsItsLeaves(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondProjectID := addDesktopProject(t, a)
	otherID := addDesktopSession(t, a, secondProjectID, "Other conversation")
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(firstID)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID)
	if !ok {
		t.Fatal("the terminal leaf did not open")
	}
	tt.Frame()
	a.activatePane("conversation-1")
	tt.Frame()
	a.closePane("conversation-1")
	tt.Frame()
	if got := worklayout.Leaves(a.paneRegion().tree); len(got) != 1 || got[0].ID != terminalLeaf {
		t.Fatalf("fixture closed down to %+v, want the terminal leaf alone", got)
	}
	savedBefore, ok := a.state.Settings.WorkspaceLayouts[projectID]
	if !ok {
		t.Fatal("the terminal-only layout was not saved")
	}
	for round := 0; round < 3; round++ {
		a.selectComposerProject(projectBy(t, a, secondProjectID))
		tt.Frame()
		a.selectSession(otherID)
		tt.Frame()
		a.selectComposerProject(projectBy(t, a, projectID))
		tt.Frame()
		if a.projectID != projectID {
			t.Fatalf("round %d landed on project %q", round, a.projectID)
		}
		got := worklayout.Leaves(a.paneRegion().tree)
		if len(got) != 1 || got[0].Kind != worklayout.PaneKindTerminal || got[0].ID != terminalLeaf {
			t.Fatalf("round %d: returning restored %+v, want the terminal leaf alone", round, got)
		}
		if a.paneRegion().active != terminalLeaf {
			t.Fatalf("round %d: active leaf = %q, want the saved terminal leaf %q", round, a.paneRegion().active, terminalLeaf)
		}
		if a.sessionID != "" {
			t.Fatalf("round %d: selected session = %q, want the canvas", round, a.sessionID)
		}
		saved, ok := a.state.Settings.WorkspaceLayouts[projectID]
		if !ok || !reflect.DeepEqual(saved, savedBefore) {
			t.Fatalf("round %d: saved fieldnotes layout changed: %+v, want %+v", round, saved, savedBefore)
		}
	}
}

// A saved layout that puts one terminal in two leaves is refused whole: the
// project opens its plain conversation leaf instead of a second terminal leaf
// that would draw "Missing terminal" and steal the focus (sections 1, 3 and 9).
func TestDuplicateTerminalLeafLayoutIsRefusedWhole(t *testing.T) {
	tree := &worklayout.Split{
		Axis: worklayout.AxisHorizontal, Ratio: .5,
		First:  &worklayout.Leaf{Kind: worklayout.PaneKindTerminal, ID: "terminal-1"},
		Second: &worklayout.Leaf{Kind: worklayout.PaneKindTerminal, ID: "terminal-2"},
	}
	root := encodePaneLayout(tree, paneLayout{terminals: map[worklayout.PaneID]string{"terminal-1": "terminal-1", "terminal-2": "terminal-1"}})
	if _, _, ok := decodePaneLayout(root); ok {
		t.Fatal("a layout naming one terminal in two leaves decoded")
	}
	a := testApp(t)
	projectID := a.projectID
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	if a.state.Settings.WorkspaceLayouts == nil {
		a.state.Settings.WorkspaceLayouts = map[string]contracts.WorkspaceLayout{}
	}
	a.state.Settings.WorkspaceLayouts[projectID] = contracts.WorkspaceLayout{Version: contracts.WorkspaceLayoutVersion, Root: root, Active: "terminal-1"}
	a.loadPaneLayout(projectID, true)
	tt.Frame()
	got := worklayout.Leaves(a.paneRegion().tree)
	if len(got) != 1 || got[0].Kind != worklayout.PaneKindSession {
		t.Fatalf("the refused layout opened %+v, want the plain conversation leaf", got)
	}
	if tt.HasText("Missing terminal") {
		t.Fatal("the refused layout drew a missing-terminal placeholder")
	}
}

// A workspace that would open a terminal the right-column workspace already
// shows brings that panel back through the shared panel entry, so its open
// count and motion follow a real open (sections 5 and 9).
func TestClaimingARightWorkspaceTerminalOpensThePanelThroughSetPanel(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	a.sidebar, a.right, a.files = false, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenSurface("terminal")
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	if !a.workspace.ShowsTerminal(terminalID) {
		t.Fatal("fixture right workspace shows no terminal")
	}
	leaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{})
	if !ok {
		t.Fatal("the workspace leaf did not open")
	}
	tt.Frame()
	a.setPanel(1, false)
	before := a.panelOpened
	a.leafWorkspaces[leaf].OpenSurface("terminal")
	if a.leafWorkspaces[leaf].ShowsTerminal(terminalID) {
		t.Fatal("a second view opened the terminal the right workspace already shows")
	}
	if !a.right {
		t.Fatal("claiming the terminal did not bring the right workspace back on screen")
	}
	if a.panelOpened[1] <= before[1] {
		t.Fatalf("panel open count = %d, want it past %d: the panel was shown without the shared panel entry", a.panelOpened[1], before[1])
	}
	tt.Frame()
}

// siblingLeafOf names the leaf a split puts beside id, when the split holds id
// as a direct child.
func siblingLeafOf(tree worklayout.Tree, id worklayout.PaneID) (worklayout.Leaf, bool) {
	split, ok := tree.(*worklayout.Split)
	if !ok {
		return worklayout.Leaf{}, false
	}
	if leaf, ok := split.First.(*worklayout.Leaf); ok && leaf.ID == id {
		if sibling, ok := split.Second.(*worklayout.Leaf); ok {
			return *sibling, true
		}
		return worklayout.Leaf{}, false
	}
	if leaf, ok := split.Second.(*worklayout.Leaf); ok && leaf.ID == id {
		if sibling, ok := split.First.(*worklayout.Leaf); ok {
			return *sibling, true
		}
		return worklayout.Leaf{}, false
	}
	if sibling, ok := siblingLeafOf(split.First, id); ok {
		return sibling, true
	}
	return siblingLeafOf(split.Second, id)
}

// A tab dragged from another workspace over a chip in a narrow column lands on
// the leaf the window shows, not on a leaf the degradation hides (sections 7
// and 12).
func TestForeignTabDropInANarrowColumnTargetsTheShownLeaf(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.sidebar, a.right, a.files = false, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(firstID)
	a.workspace.OpenSurface("files")
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	shownLeaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "changes", ID: "changes"})
	if !ok {
		t.Fatal("the shown workspace leaf did not open")
	}
	tt.Frame()
	tt.Resize(1080, 900)
	tt.Frame()
	if a.splitPanesVisible() {
		t.Fatalf("fixture column %g is not narrow", a.conversationArea().W)
	}
	if a.paneRegion().active != shownLeaf {
		t.Fatalf("fixture active leaf = %q, want the shown workspace leaf %q", a.paneRegion().active, shownLeaf)
	}
	from := tabCenter(t, tt, "Files")
	to := tabCenter(t, tt, "Changes")
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	sibling, ok := siblingLeafOf(a.paneRegion().tree, shownLeaf)
	if !ok {
		t.Fatalf("the drop did not split the shown leaf %q: %+v", shownLeaf, worklayout.Leaves(a.paneRegion().tree))
	}
	if sibling.ID == "conversation-1" || sibling.Kind != worklayout.PaneKindWorkspace {
		t.Fatalf("the drop split off %+v, want a new workspace leaf beside the shown leaf", sibling)
	}
	if !a.leafWorkspaces[sibling.ID].HoldsTab("files", "files") {
		t.Fatalf("the new leaf tabs = %+v, want the dragged files tab", workspaceTabs(a.leafWorkspaces[sibling.ID]))
	}
	if got := a.paneSession("conversation-1"); got != firstID {
		t.Fatalf("the hidden conversation leaf changed to %q", got)
	}
}

// Undoing a layout change that moved no tab out of the right-column workspace
// leaves its tab list and the tab it shows as the user left them: the
// snapshot's active tab does not come back (sections 9 and 11).
func TestUndoOfUnrelatedSplitKeepsTheRightActiveTab(t *testing.T) {
	a := fileProjectApp(t)
	secondID := a.state.Sessions[1].ID
	a.sidebar, a.right, a.files = false, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenFile(a.projectID + ":internal/layout.go")
	a.workspace.OpenFile(a.projectID + ":internal/theme.go")
	tt := ui.NewTester(a.View, 1800, 880)
	tt.Frame()
	if tabs, active := a.workspace.Tabs(); len(tabs) != 2 || active != 1 {
		t.Fatalf("fixture right tabs = %+v active %d, want two tabs with the second shown", tabs, active)
	}
	if _, ok := a.splitPane(a.paneRegion().active, worklayout.SideRight, secondID); !ok {
		t.Fatalf("fixture could not split the conversation column: %+v", worklayout.Leaves(a.paneRegion().tree))
	}
	tt.Frame()
	tt.ClickAt(tabCenter(t, tt, "layout.go"))
	tt.Frame()
	if tabs, active := a.workspace.Tabs(); len(tabs) != 2 || active != 0 {
		t.Fatalf("the click did not select the first tab: tabs=%+v active=%d", tabs, active)
	}
	if !a.undoPaneLayout(nil) {
		t.Fatal("undo reported no step to take")
	}
	tt.Frame()
	if tabs, active := a.workspace.Tabs(); len(tabs) != 2 || active != 0 {
		t.Fatalf("undoing the split changed the right workspace: tabs=%+v active=%d, want the first tab still shown", tabs, active)
	}
	if got := worklayout.Leaves(a.paneRegion().tree); len(got) != 1 {
		t.Fatalf("undo restored %+v, want the single conversation leaf", got)
	}
}

// Undoing a layout change never reopens a tab the user closed in the
// right-column workspace after the layout step was remembered (sections 9
// and 11).
func TestUndoOfUnrelatedSplitDoesNotReopenAClosedTab(t *testing.T) {
	a := fileProjectApp(t)
	secondID := a.state.Sessions[1].ID
	a.sidebar, a.right, a.files = false, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenFile(a.projectID + ":internal/layout.go")
	tt := ui.NewTester(a.View, 1800, 880)
	tt.Frame()
	if _, ok := a.splitPane(a.paneRegion().active, worklayout.SideRight, secondID); !ok {
		t.Fatalf("fixture could not split the conversation column: %+v", worklayout.Leaves(a.paneRegion().tree))
	}
	tt.Frame()
	a.workspace.CloseActive()
	tt.Frame()
	if a.workspace.HoldsTab("file", a.projectID+":internal/layout.go") {
		t.Fatalf("fixture tab stayed open: %+v", workspaceTabs(a.workspace))
	}
	if !a.undoPaneLayout(nil) {
		t.Fatal("undo reported no step to take")
	}
	tt.Frame()
	if a.workspace.HoldsTab("file", a.projectID+":internal/layout.go") {
		t.Fatalf("undo reopened the tab the user closed: %+v", workspaceTabs(a.workspace))
	}
	if tabs := workspaceTabs(a.workspace); len(tabs) != 0 {
		t.Fatalf("undo touched the right workspace: %+v", tabs)
	}
}

// Returning to the canvas after leaving a project whose layout holds only a
// terminal leaf keeps that layout: the canvas selection updates the selection
// only, never opens a blank conversation leaf, and never rewrites the saved
// layout (sections 9 and 12).
func TestCanvasReturnIntoATerminalOnlyLayoutKeepsItsLeaves(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondProjectID := addDesktopProject(t, a)
	otherID := addDesktopSession(t, a, secondProjectID, "Other conversation")
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(firstID)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID)
	if !ok {
		t.Fatal("the terminal leaf did not open")
	}
	tt.Frame()
	a.activatePane("conversation-1")
	tt.Frame()
	a.closePane("conversation-1")
	tt.Frame()
	if got := worklayout.Leaves(a.paneRegion().tree); len(got) != 1 || got[0].ID != terminalLeaf {
		t.Fatalf("fixture closed down to %+v, want the terminal leaf alone", got)
	}
	savedBefore, ok := a.state.Settings.WorkspaceLayouts[projectID]
	if !ok {
		t.Fatal("the terminal-only layout was not saved")
	}
	for round := 0; round < 3; round++ {
		// Going to another project's conversation remembers the fieldnotes
		// canvas; returning to the canvas switches back through the selection.
		a.selectSession(otherID)
		tt.Frame()
		if a.projectID != secondProjectID {
			t.Fatalf("round %d: selecting chat-6 landed on %q, want gcode", round, a.projectID)
		}
		a.selectSession("")
		tt.Frame()
		if a.projectID != projectID {
			t.Fatalf("round %d: returning to the canvas landed on %q, want fieldnotes", round, a.projectID)
		}
		if a.sessionID != "" {
			t.Fatalf("round %d: selected session = %q, want the canvas", round, a.sessionID)
		}
		got := worklayout.Leaves(a.paneRegion().tree)
		if len(got) != 1 || got[0].Kind != worklayout.PaneKindTerminal || got[0].ID != terminalLeaf {
			t.Fatalf("round %d: returning to the canvas grew the layout to %+v, want the terminal leaf alone", round, got)
		}
		if a.paneRegion().active != terminalLeaf {
			t.Fatalf("round %d: active leaf = %q, want %q", round, a.paneRegion().active, terminalLeaf)
		}
		saved, ok := a.state.Settings.WorkspaceLayouts[projectID]
		if !ok || !reflect.DeepEqual(saved, savedBefore) {
			t.Fatalf("round %d: saved fieldnotes layout changed: %+v, want %+v", round, saved, savedBefore)
		}
	}
}

// Undoing a drag out of the right-column workspace after the window moved to
// another conversation returns the tab, its document and its unsaved edit to
// the conversation that had it, not to a released leaf that takes them with it
// (sections 9 and 11).
func TestUndoAfterLeavingTheConversationReturnsTheDraggedOutTab(t *testing.T) {
	a := fileProjectApp(t)
	secondID := a.state.Sessions[1].ID
	a.sidebar, a.right, a.files = false, true, false
	a.panelOpened = [3]uint64{1, 2, 3}
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenFile(a.projectID + ":internal/layout.go")
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	enableWorkspaceAutosave(a)
	editWorkspaceTypes(t, tt, "X", a.projectID+":internal/layout.go", "layout.go", a.workspace)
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
	if pending := a.leafWorkspaces[moved].PendingAutosaves(); len(pending) != 1 || !strings.Contains(pending[0].Text, "X") {
		t.Fatalf("the moved leaf did not take the unsaved edit: %+v", pending)
	}
	// The window leaves chat-0 for another conversation of the same project:
	// the right workspace now shows chat-1's scope, not the one the tab left.
	a.selectSession(secondID)
	tt.Frame()
	if a.sessionID != secondID || a.workspace.HoldsTab("file", a.projectID+":internal/layout.go") {
		t.Fatalf("fixture left session %q with the tab still open in the right workspace", a.sessionID)
	}
	if !a.undoPaneLayout(nil) {
		t.Fatal("undo reported no step to take")
	}
	tt.Frame()
	got := worklayout.Leaves(a.paneRegion().tree)
	if len(got) != 1 || got[0].ID != "conversation-1" {
		t.Fatalf("undo restored %+v, want the single conversation leaf", got)
	}
	if a.leafWorkspaces[moved] != nil {
		t.Fatal("undo kept the removed leaf's workbench state")
	}
	if !a.workspace.HoldsTab("file", a.projectID+":internal/layout.go") {
		t.Fatalf("undo lost the file tab the drag moved out of chat-0: tabs=%+v", workspaceTabs(a.workspace))
	}
	pending := a.workspace.PendingAutosaves()
	if len(pending) != 1 || pending[0].ID != a.projectID+":internal/layout.go" || !strings.Contains(pending[0].Text, "X") {
		t.Fatalf("undo lost the unsaved edit: %+v", pending)
	}
	editWorkspaceTypes(t, tt, "Y", a.projectID+":internal/layout.go", "layout.go", a.workspace)
	if pending := a.workspace.PendingAutosaves(); len(pending) != 1 || !strings.Contains(pending[0].Text, "X") || !strings.Contains(pending[0].Text, "Y") {
		t.Fatalf("editing the restored document lost text: %+v", pending)
	}
}

func TestWorkspaceCloseAndUndoProtectManualFileEdits(t *testing.T) {
	a := fileProjectApp(t)
	first := a.state.Sessions[0].ID
	second := addDesktopProject(t, a)
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.Files.Autosave = false
	a.workspace.Update(a.state)
	tt := ui.NewTester(a.View, 1900, 900)
	tt.Frame()
	id := a.projectID + ":internal/layout.go"
	leaf, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "file", ID: id})
	if !ok {
		t.Fatal("open workspace")
	}
	state := a.leafWorkspaces[leaf]
	tt.Frame()
	typeText := func(s string) {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleTextField, "layout.go")
		if !ok {
			t.Fatal("missing editor")
		}
		tt.ClickAt(info.Bounds.Center())
		tt.Type(s)
		tt.Frame()
	}
	typeText("Q")
	if len(state.ModifiedFiles()) != 1 {
		t.Fatal("missing manual edit")
	}
	history := len(a.paneUndo)
	for _, action := range []func(){func() { a.closePane(leaf) }, func() {
		if a.undoPaneLayout(nil) {
			t.Fatal("undo dropped the only copy")
		}
	}} {
		action()
		tt.Frame()
		if err := tt.Click("Cancel"); err != nil {
			t.Fatalf("no save confirmation: %v", err)
		}
		tt.Frame()
		if a.leafWorkspaces[leaf] != state || len(a.paneUndo) != history || len(state.ModifiedFiles()) != 1 {
			t.Fatal("cancel discarded unsaved workspace")
		}
	}
	a.selectComposerProject(projectBy(t, a, second))
	tt.Frame()
	if a.projectID != second || a.leafWorkspaces[leaf] == state {
		t.Fatal("workspace leaked into the second project")
	}
	a.selectSession(first)
	tt.Frame()
	if restored := a.leafWorkspaces[leaf]; restored == nil || len(restored.ModifiedFiles()) != 1 {
		t.Fatal("project switch lost manual edit")
	}
	typeText("R")
	a.closePane(leaf)
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	path := filepath.Join(a.state.Projects[0].Path, "internal", "layout.go")
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "Q") || !strings.Contains(string(data), "R") || a.leafWorkspaces[leaf] != nil {
		t.Fatalf("confirmed save: %q %v, open=%t", data, err, a.leafWorkspaces[leaf] != nil)
	}
}
