package desktop

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// layoutTree is a three-leaf tree for the encoding tests: two conversations
// side by side, and the right side split top over bottom.
func layoutTree() worklayout.Tree {
	return &worklayout.Split{
		Axis:  worklayout.AxisHorizontal,
		Ratio: .4,
		First: &worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: "conversation-1"},
		Second: &worklayout.Split{
			Axis:   worklayout.AxisVertical,
			Ratio:  .6,
			First:  &worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: "conversation-2"},
			Second: &worklayout.Leaf{Kind: worklayout.PaneKindTerminal, ID: "conversation-3"},
		},
	}
}

// layoutSessions is what layoutTree's leaves carry: two conversations and the
// host terminal the third leaf names.
func layoutSessions() paneLayout {
	return paneLayout{
		sessions: map[worklayout.PaneID]string{
			"conversation-1": "chat-0",
			"conversation-2": "chat-1",
		},
		terminals:  map[worklayout.PaneID]string{"conversation-3": "terminal-1"},
		workspaces: map[worklayout.PaneID]paneWorkspace{},
	}
}

// A saved layout restores the same tree, the same conversations and the same
// ratios, so a project reopens where the user left it.
func TestPaneLayoutEncodingRoundTrip(t *testing.T) {
	tree := layoutTree()
	saved := encodePaneLayout(tree, layoutSessions())
	restored, layout, ok := decodePaneLayout(saved)
	if !ok {
		t.Fatal("the layout this build wrote was refused")
	}
	if got := worklayout.Leaves(restored); len(got) != 3 {
		t.Fatalf("restored %d leaves, want 3", len(got))
	}
	if layout.sessions["conversation-1"] != "chat-0" || layout.terminals["conversation-3"] != "terminal-1" {
		t.Fatalf("restored layout = %+v", layout)
	}
	if _, session := layout.sessions["conversation-3"]; session {
		t.Fatalf("a terminal leaf carried a conversation: %+v", layout.sessions)
	}
	root := restored.(*worklayout.Split)
	if math.Abs(root.Ratio-.4) > 1e-9 {
		t.Fatalf("root ratio = %g, want .4", root.Ratio)
	}
	if got := root.Second.(*worklayout.Split).Ratio; math.Abs(got-.6) > 1e-9 {
		t.Fatalf("inner ratio = %g, want .6", got)
	}
	// The restored tree lays out to the same rectangles as the original, so a
	// saved ratio never drifts into pixels.
	area := worklayout.Rect{W: 1200, H: 800}
	before, after := worklayout.Layout(tree, area), worklayout.Layout(restored, area)
	for id, rect := range before {
		if got := after[id]; got != rect {
			t.Fatalf("leaf %s restored at %+v, want %+v", id, got, rect)
		}
	}
}

// A layout this build cannot trust is refused whole: a reader must never draw
// half of a damaged tree.
func TestPaneLayoutRefusesDamagedNodes(t *testing.T) {
	for _, tc := range []struct {
		name string
		node contracts.WorkspaceLayoutNode
	}{
		{"empty", contracts.WorkspaceLayoutNode{}},
		{"split without a second child", contracts.WorkspaceLayoutNode{
			Axis: "horizontal", Ratio: .5,
			First: &contracts.WorkspaceLayoutNode{Pane: "conversation-1", Kind: "session"},
		}},
		{"unknown kind", contracts.WorkspaceLayoutNode{Pane: "conversation-1", Kind: "browser"}},
		{"unknown axis", contracts.WorkspaceLayoutNode{
			Axis: "diagonal", Ratio: .5,
			First:  &contracts.WorkspaceLayoutNode{Pane: "conversation-1", Kind: "session"},
			Second: &contracts.WorkspaceLayoutNode{Pane: "conversation-2", Kind: "session"},
		}},
		{"leaf with children", contracts.WorkspaceLayoutNode{
			Pane: "conversation-1", Kind: "session",
			First: &contracts.WorkspaceLayoutNode{Pane: "conversation-2", Kind: "session"},
		}},
		{"a pane twice", contracts.WorkspaceLayoutNode{
			Axis: "horizontal", Ratio: .5,
			First:  &contracts.WorkspaceLayoutNode{Pane: "conversation-1", Kind: "session"},
			Second: &contracts.WorkspaceLayoutNode{Pane: "conversation-1", Kind: "session"},
		}},
		{"terminal leaf without a terminal", contracts.WorkspaceLayoutNode{
			Pane: "terminal-1", Kind: "terminal",
		}},
		{"workspace tab without a kind", contracts.WorkspaceLayoutNode{
			Pane: "workspace-1", Kind: "workspace",
			Tabs: []contracts.WorkspaceLayoutTab{{Kind: "", ID: "files"}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, ok := decodePaneLayout(tc.node); ok {
				t.Fatal("a damaged layout was accepted")
			}
		})
	}
	// A ratio outside the unit interval is not damage: the split takes half
	// and half instead of refusing the whole layout.
	if tree, _, ok := decodePaneLayout(contracts.WorkspaceLayoutNode{
		Axis: "horizontal", Ratio: 0,
		First:  &contracts.WorkspaceLayoutNode{Pane: "conversation-1", Kind: "session"},
		Second: &contracts.WorkspaceLayoutNode{Pane: "conversation-2", Kind: "session"},
	}); !ok || tree.(*worklayout.Split).Ratio != .5 {
		t.Fatalf("a zero ratio was not repaired: %+v", tree)
	}
}

// A layout is saved per project: switching projects switches the tree with it,
// and coming back restores the arrangement the user left (section 9).
func TestLayoutFollowsTheProject(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	secondProjectID := addDesktopProject(t, a)
	otherID := addDesktopSession(t, a, secondProjectID, "Other conversation")
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 2 {
		t.Fatalf("fixture opened %d leaves", len(leaves))
	}
	if a.projectID != projectID {
		t.Fatalf("fixture is on project %q", a.projectID)
	}
	saved := a.state.Settings.WorkspaceLayouts[projectID]
	if saved.Version != contracts.WorkspaceLayoutVersion || len(worklayout.Leaves(mustDecode(t, saved))) != 2 {
		t.Fatalf("the split was not saved: %+v", saved)
	}
	// Another project has no layout of its own, so it opens on one leaf.
	a.selectSession(otherID)
	tt.Frame()
	if a.projectID != secondProjectID {
		t.Fatalf("selecting another project's conversation stayed on %q", a.projectID)
	}
	if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 1 {
		t.Fatalf("the other project opened %d leaves, want its own single leaf", len(leaves))
	}
	if a.paneSession(a.paneRegion().active) != otherID {
		t.Fatalf("the other project opened on %q", a.paneSession(a.paneRegion().active))
	}
	// Returning restores the split exactly.
	a.selectSession(firstID)
	tt.Frame()
	if a.projectID != projectID {
		t.Fatalf("returning stayed on %q", a.projectID)
	}
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 || a.paneSession(leaves[0].ID) != firstID || a.paneSession(leaves[1].ID) != secondID {
		t.Fatalf("returning restored %+v", leaves)
	}
}

// mustDecode reads a saved layout the tests just wrote, or fails the test.
func mustDecode(t *testing.T, layout contracts.WorkspaceLayout) worklayout.Tree {
	t.Helper()
	tree, _, ok := decodePaneLayout(layout.Root)
	if !ok {
		t.Fatalf("saved layout does not decode: %+v", layout)
	}
	return tree
}

// A deleted project takes its layout with it, so the store does not keep trees
// for projects nobody can open.
func TestDeletedProjectDropsItsLayout(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	a.state.Settings.WorkspaceLayouts = map[string]contracts.WorkspaceLayout{
		projectID: {Version: contracts.WorkspaceLayoutVersion, Root: encodePaneLayout(layoutTree(), layoutSessions())},
		"retired": {Version: contracts.WorkspaceLayoutVersion, Root: encodePaneLayout(layoutTree(), layoutSessions())},
	}
	a.prunePaneLayouts(a.state.Projects)
	if _, ok := a.state.Settings.WorkspaceLayouts["retired"]; ok {
		t.Fatal("a deleted project kept its layout")
	}
	if _, ok := a.state.Settings.WorkspaceLayouts[projectID]; !ok {
		t.Fatal("a live project lost its layout")
	}
}

// One change writes the layout once: a drag's every frame and a re-save of the
// same tree reach the store as one write, not as one per step (section 9).
func TestLayoutIsWrittenOncePerChange(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	holdDesktopJobs(t, a)
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	writes := func() int {
		count := 0
		for _, command := range queuedOperations[contracts.UpdateSettings](a) {
			if command.Settings != nil {
				count++
			}
		}
		return count
	}
	before := writes()
	a.openSessionBeside(secondID)
	// One split is one change: the saved tree arrives with it, once.
	if wrote := writes() - before; wrote != 1 {
		t.Fatalf("one split wrote %d times, want 1", wrote)
	}
	// A save that ends on the tree the store already holds writes nothing:
	// a drag's frames never each cost a write.
	a.savePaneLayout()
	if wrote := writes() - before; wrote != 1 {
		t.Fatalf("a repeated save wrote again (%d writes)", wrote)
	}
}

// Undoing a layout change returns the exact arrangement the change replaced,
// and an empty stack reports that there was nothing to undo.
func TestUndoRestoresThePreviousLayout(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	if len(a.paneUndo) != 1 {
		t.Fatalf("the split left %d undo steps", len(a.paneUndo))
	}
	if !a.undoPaneLayout(nil) {
		t.Fatal("undo reported no step to take")
	}
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 1 || a.paneSession(leaves[0].ID) != firstID {
		t.Fatalf("undo left %+v", leaves)
	}
	if a.sessionID != firstID {
		t.Fatalf("undo focused %q", a.sessionID)
	}
	if a.undoPaneLayout(nil) {
		t.Fatal("a second undo found a step where there was none")
	}
}

// The undo stack keeps the documented ten steps, so a long session of layout
// edits cannot grow without bound.
func TestUndoStackKeepsTenSteps(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	a.openSessionBeside(secondID)
	for i := 0; i < 12; i++ {
		// Every ratio change is one layout operation, and one undo step.
		a.nudgePaneSeam(worklayout.Path(nil), 25, a.conversationArea())
	}
	if len(a.paneUndo) != paneHistoryDepth {
		t.Fatalf("the stack holds %d steps, want %d", len(a.paneUndo), paneHistoryDepth)
	}
}

// A reference chip is content, not layout: it never enters the layout's undo
// stack, so undoing a layout change can never eat a draft (section 11).
func TestReferenceDoesNotEnterTheUndoStack(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	thirdID := addDesktopSession(t, a, a.projectID, "Third conversation")
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	if len(a.paneUndo) != 1 {
		t.Fatalf("fixture left %d steps", len(a.paneUndo))
	}
	// The reference lands in the first leaf's conversation, which is the one
	// the undo restores, so the draft belongs to the same conversation before
	// and after.
	first := worklayout.Leaves(a.paneRegion().tree)[0].ID
	a.paneRegion().active = first
	a.selectSession(a.paneSession(first))
	ref := contracts.PromptReference{Kind: "session", ID: thirdID, Label: "Third"}
	a.insertPaneReference(nil, first, ref)
	if len(a.paneUndo) != 1 {
		t.Fatalf("a reference push left %d steps", len(a.paneUndo))
	}
	if !promptHasReference(a.draft, ref) {
		t.Fatal("the reference did not reach the draft")
	}
	a.undoPaneLayout(nil)
	tt.Frame()
	// The draft survives the layout undo: content is not the layout's.
	if !promptHasReference(a.draft, ref) {
		t.Fatalf("undoing a layout change touched the draft: %q", a.draft)
	}
}

// A conversation divider is a splitter assistive technology can read, with the
// share its split gives the first side (section 11).
func TestConversationSeamExposesItsRatio(t *testing.T) {
	_, tt, _ := splitTestApp(t)
	info, ok := tt.AccessByRole(ui.RoleSplitter, "Conversation divider")
	if !ok {
		t.Fatal("the conversation seam is not exposed as a splitter")
	}
	if info.Min != 0 || info.Max != 100 {
		t.Fatalf("splitter range = %g..%g, want 0..100", info.Min, info.Max)
	}
	if math.Abs(info.Now-50) > .01 {
		t.Fatalf("splitter reports %g%%, want the even split", info.Now)
	}
}

// An arrow key moves a focused divider one committed step, in the direction of
// its axis, and stops at the leaves' minimums.
func TestConversationSeamKeyboardMoves(t *testing.T) {
	a, tt, _ := splitTestApp(t)
	if err := tt.Focus("Conversation divider"); err != nil {
		t.Fatal(err)
	}
	before, ok := worklayout.SplitRatio(a.paneRegion().tree, nil)
	if !ok {
		t.Fatal("the split has no ratio")
	}
	tt.Key(0, ui.KeyRight)
	after, ok := worklayout.SplitRatio(a.paneRegion().tree, nil)
	if !ok {
		t.Fatal("the split lost its ratio")
	}
	area := a.conversationArea()
	if want := before + float64(paneSeamKeyStep)/area.W; math.Abs(after-want) > 1e-6 {
		t.Fatalf("ratio = %g, want %g", after, want)
	}
	// The step is one committed change, not a drag Escape can restore.
	if a.dragOrigin.known {
		t.Fatal("a key step left a drag origin behind")
	}
	if _, saved := a.state.Settings.WorkspaceLayouts[a.projectID]; !saved {
		t.Fatal("the key step was not saved")
	}
	// Holding the key down reaches the limit, not past it.
	for i := 0; i < 200; i++ {
		tt.Key(0, ui.KeyRight)
	}
	ratio, _ := worklayout.SplitRatio(a.paneRegion().tree, nil)
	if low, high, ok := worklayout.RatioLimits(a.paneRegion().tree, area, nil, a.paneConstraints()); ok {
		if ratio > high+1e-6 {
			t.Fatalf("ratio = %g passed the %g limit", ratio, high)
		}
		if low > high {
			t.Fatalf("limits %g..%g are inverted", low, high)
		}
	}
}

// A held pointer on the divider previews its travel and commits once on release
// (section 4): the tree follows the pointer, the store hears of it once the
// pointer lets go.
func TestConversationSeamDragPreviewsAndCommits(t *testing.T) {
	a, tt, _ := splitTestApp(t)
	divider, ok := tt.Find("Conversation divider")
	if !ok {
		t.Fatal("the conversation seam has no handle")
	}
	area := a.conversationArea()
	start := divider.Center()
	tt.Press(start, 0)
	for i := 1; i <= 3; i++ {
		tt.MoveTo(ui.Point{X: start.X + float32(i*40), Y: start.Y})
		ratio, ok := worklayout.SplitRatio(a.paneRegion().tree, nil)
		if !ok {
			t.Fatal("the split lost its ratio mid-drag")
		}
		if want := .5 + float64(i*40)/area.W; math.Abs(ratio-want) > 1e-6 {
			t.Fatalf("step %d: ratio = %g, want %g", i, ratio, want)
		}
	}
	tt.Release(ui.Point{X: start.X + 120, Y: start.Y})
	saved := a.state.Settings.WorkspaceLayouts[a.projectID]
	ratio, ok := worklayout.SplitRatio(mustDecode(t, saved), nil)
	if !ok {
		t.Fatal("the saved layout has no ratio")
	}
	if want := .5 + 120/area.W; math.Abs(ratio-want) > 1e-6 {
		t.Fatalf("the store kept ratio %g, want %g", ratio, want)
	}
	// One gesture is one undo step.
	if len(a.paneUndo) != 2 {
		t.Fatalf("the drag left %d undo steps, want the split and the drag", len(a.paneUndo))
	}
}

// Escape cancels a divider drag and puts the ratio back where it started; the
// store never hears of the cancelled move (section 4).
func TestConversationSeamEscapeRestores(t *testing.T) {
	a, tt, _ := splitTestApp(t)
	divider, ok := tt.Find("Conversation divider")
	if !ok {
		t.Fatal("the conversation seam has no handle")
	}
	start := divider.Center()
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X + 160, Y: start.Y})
	if ratio, _ := worklayout.SplitRatio(a.paneRegion().tree, nil); ratio <= .5 {
		t.Fatalf("the drag did not preview: ratio %g", ratio)
	}
	tt.Key(0, ui.KeyEscape)
	ratio, _ := worklayout.SplitRatio(a.paneRegion().tree, nil)
	if math.Abs(ratio-.5) > 1e-6 {
		t.Fatalf("Escape left ratio %g, want the starting half", ratio)
	}
	tt.Release(ui.Point{X: start.X + 160, Y: start.Y})
	saved := a.state.Settings.WorkspaceLayouts[a.projectID]
	if kept, _ := worklayout.SplitRatio(mustDecode(t, saved), nil); math.Abs(kept-.5) > 1e-6 {
		t.Fatalf("a cancelled drag reached the store: ratio %g", kept)
	}
}

// A double click returns a divider to half and half (section 4).
func TestConversationSeamDoubleClickResets(t *testing.T) {
	a, tt, _ := splitTestApp(t)
	area := a.conversationArea()
	a.nudgePaneSeam(worklayout.Path(nil), 60, area)
	tt.Frame()
	divider, ok := tt.Find("Conversation divider")
	if !ok {
		t.Fatal("the conversation seam has no handle")
	}
	handle := divider.Center()
	tt.PressButton(handle, 0, 2)
	tt.ReleaseButton(handle, 0)
	ratio, _ := worklayout.SplitRatio(a.paneRegion().tree, nil)
	if math.Abs(ratio-.5) > 1e-6 {
		t.Fatalf("double click left ratio %g, want .5", ratio)
	}
	if _, ok := a.state.Settings.WorkspaceLayouts[a.projectID]; !ok {
		t.Fatal("the reset was not saved")
	}
}

// A column too narrow for two conversation leaves shows the active one alone,
// and widening it brings the split back exactly where it was (section 12).
func TestNarrowWindowDegradesToSingleLeaf(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	active := a.paneRegion().active
	inactive := leaves[0].ID
	if inactive == active {
		inactive = leaves[1].ID
	}
	tt.Resize(600, 700)
	tt.Frame()
	// One leaf means today's frame: no header and no seam. The inactive
	// conversation has no close control and no pane header on screen.
	inactiveTitle := a.paneTitle(a.sessionOfLeaf(inactive), true)
	if _, ok := tt.Find(paneCloseName(inactiveTitle)); ok {
		t.Fatal("the degraded column still drew the inactive leaf's header")
	}
	if tt.HasText("This conversation is gone") {
		t.Fatal("the degraded column drew a placeholder")
	}
	// The active conversation fills the whole column.
	if !tt.HasText("Message") {
		t.Fatal("the degraded column lost its conversation")
	}
	// The tree itself is untouched: the split is a display decision, not an
	// edit, so widening brings both leaves back.
	if kept := worklayout.Leaves(a.paneRegion().tree); len(kept) != 2 {
		t.Fatalf("degrading edited the tree down to %d leaves", len(kept))
	}
	tt.Resize(1600, 880)
	tt.Frame()
	if got := worklayout.Leaves(a.paneRegion().tree); len(got) != 2 {
		t.Fatalf("the tree lost its leaves: %d", len(got))
	}
	// Both headers are back, so both leaves draw.
	for _, leaf := range leaves {
		title := a.paneTitle(a.sessionOfLeaf(leaf.ID), true)
		if _, ok := tt.Find(paneCloseName(title)); !ok {
			t.Fatalf("widening did not bring back leaf %s", leaf.ID)
		}
	}
}

// A conversation that was archived leaves its leaf in place: the layout is not
// reflowed, and the leaf offers the close control that takes it out (section 9).
func TestArchivedConversationKeepsItsLeaf(t *testing.T) {
	app := testApp(t)
	firstID := app.state.Sessions[0].ID
	archivedID := addDesktopSession(t, app, app.projectID, "Archived")
	desktopExecute(t, app.service, contracts.ArchiveSession{ID: archivedID, Enabled: true})
	app.apply(desktopSnapshot(t, app.service))
	tt := ui.NewTester(app.View, 1600, 880)
	app.sidebar = false
	tt.Frame()
	// chat-9 is archived in the fixture, so a leaf pointing at it is dangling.
	app.selectSession(firstID)
	app.openSessionBeside(archivedID)
	tt.Frame()
	leaves := worklayout.Leaves(app.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("the split holds %d leaves", len(leaves))
	}
	if !tt.HasText("This conversation is gone") {
		t.Fatal("the dangling leaf has no placeholder")
	}
	// The fixture language is English, so the placeholder's header names the
	// leaf the way the view does.
	danglingTitle := "Missing conversation"
	if _, ok := tt.Find(paneCloseName(danglingTitle)); !ok {
		t.Fatal("the dangling leaf offers no close control")
	}
	// The rest of the layout stays where it was: the archived conversation
	// does not make the other leaf grow.
	if box := paneLeafBox(app, leaves[0].ID); math.Abs(box.W-(app.liveFrame().Rects[columnChat].W-float64(design.WorkspaceGap))/2) > 1 {
		t.Fatalf("the live leaf moved to %g", box.W)
	}
	if err := tt.Click(paneCloseName(danglingTitle)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if after := worklayout.Leaves(app.paneRegion().tree); len(after) != 1 || after[0].ID != leaves[0].ID {
		t.Fatalf("closing the dangling leaf left %+v", after)
	}
}

// Closing a leaf cancels the window's subscription, never the host's task: the
// run, its tools and its terminal keep going (section 9).
func TestClosingALeafKeepsTheRun(t *testing.T) {
	app := testApp(t)
	secondID := app.state.Sessions[1].ID
	holdDesktopJobs(t, app)
	tt := ui.NewTester(app.View, 1600, 880)
	app.sidebar = false
	tt.Frame()
	app.selectSession(app.state.Sessions[0].ID)
	app.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(app.paneRegion().tree)
	title := app.paneTitle(app.sessionOfLeaf(leaves[1].ID), true)
	if err := tt.Click(paneCloseName(title)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, command := range queuedOperations[contracts.StopMessage](app) {
		if command.SessionID != "" {
			t.Fatal("closing a leaf stopped the run it was showing")
		}
	}
	// The conversation itself is still there: the host owns it, not the leaf.
	if _, ok := app.sessionByID(secondID); !ok {
		t.Fatal("closing a leaf removed the conversation")
	}
}

func TestRightSeamReflowsBothConversationsWhileHeld(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			child := createSideSession(t, a)
			holdDesktopJobs(t, a)
			a.rightWidth = 560
			a.sidebar, a.right, a.files = false, true, false
			a.expanded["session-info-user"] = true
			a.workspace.OpenSession(child.ID)
			a.state.Settings.Appearance.Mode = mode
			a.state.Settings.Appearance.ThemeID = "gcode-" + mode
			a.state.Settings.Appearance.TranscriptWidth = 800
			a.workspace.Update(a.state)
			a.state.Messages[a.sessionID] = append(a.state.Messages[a.sessionID], contracts.Message{
				ID: "table", SessionID: a.sessionID, Role: "assistant", TurnID: "table",
				Blocks: []contracts.Block{{ID: "table", Kind: "text", Text: "| File | Status |\n|---|---|\n| layout.go | Updated |\n"}},
			})
			a.state.Revision++
			a.publishTranscriptUpdates()
			tt := ui.NewTester(a.View, 1400, 880)
			defer tt.Close()
			tt.Advance(time.Second)
			if a.palette.ID != "gcode-"+mode {
				t.Fatalf("theme = %s, want %s", a.palette.ID, mode)
			}
			check := func(phase string, wantX float32) {
				t.Helper()
				chat, tools := conversationAreaBox(t, tt), a.sideComposer(child.ID).Surface
				workspace, found := tt.Find("Workspace surface")
				table, shown := tt.Find("Table frame")
				main := a.composerSurface
				t.Logf("%s divider=%g viewport=%+v table=%+v composer=%+v workspace=%+v side=%+v", phase, workspace.X, a.conversationViewport, table, main, workspace, tools)
				writeTranscriptTableEvidence(t, tt, "seam-"+mode+"-"+phase)
				if !found || !shown || chat.X != design.WorkspaceInset || chat.X+chat.W != wantX-design.WorkspaceGap/2 || a.conversationViewport.W != chat.W ||
					workspace.X != wantX+design.WorkspaceGap/2 || workspace.W != 1400-design.WorkspaceInset-wantX-design.WorkspaceGap/2 ||
					main.Center().X != chat.Center().X || main.W != min(chat.W-32, 800) ||
					table.Center().X != chat.Center().X || table.W != min(chat.W, 800)-48 ||
					tools.Center().X != workspace.Center().X || tools.W != min(workspace.W-32, 800) {
					t.Errorf("%s: content did not follow divider at %g", phase, wantX)
				}
			}
			at := ui.Point{X: 1400 - design.WorkspaceInset - a.rightWidth - design.WorkspaceGap/2, Y: 440}
			check("start", at.X)
			tt.Press(at, 0)
			for _, x := range []float32{680, 580, 900} {
				tt.MoveTo(ui.Point{X: x, Y: at.Y})
				check(fmt.Sprintf("held-%g", x), x)
			}
			main, side := a.composerSurface, a.sideComposer(child.ID).Surface
			tt.Release(ui.Point{X: 900, Y: at.Y})
			check("released", 900)
			if a.composerSurface != main || a.sideComposer(child.ID).Surface != side {
				t.Fatal("releasing the divider moved a composer")
			}
			if want := float64(1400 - design.WorkspaceInset - 900 - design.WorkspaceGap/2); a.state.Settings.RightPaneWidth != want {
				t.Fatalf("stored right pane width = %g, want %g", a.state.Settings.RightPaneWidth, want)
			}
		})
	}
}

// A terminal leaf needs enough columns to be worth splitting: the column floor
// is a real constraint once a measured cell width is known (section 3).
func TestTerminalMinimumColumnsGateASplit(t *testing.T) {
	// A terminal cell at the fixture's 13pt mono font is about 7.8 points:
	// sixty columns need 468, more than the 360 the kind's own floor asks.
	c := worklayout.DefaultConstraints()
	c.CellWidth = 7.8
	if got, want := c.MinSize(worklayout.PaneKindTerminal).W, float64(worklayout.TerminalMinColumns)*7.8; got != want {
		t.Fatalf("terminal floor = %g, want %g", got, want)
	}
	area := worklayout.Rect{W: 800, H: 600}
	tree := &worklayout.Split{
		Axis: worklayout.AxisHorizontal, Ratio: .5,
		First:  &worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: "conversation-1"},
		Second: &worklayout.Leaf{Kind: worklayout.PaneKindTerminal, ID: "terminal-1"},
	}
	c.Area = area
	// 800 points cannot hold the conversation's 360 and the terminal's 468
	// columns at any ratio.
	if _, _, ok := worklayout.RatioLimits(tree, area, nil, c); ok {
		t.Fatal("a split that cannot hold sixty columns reported usable limits")
	}
	// Without a measured cell width the terminal's own 360 floor applies and
	// the same layout is fine: 800 holds 360 and 360.
	c.CellWidth = 0
	if _, _, ok := worklayout.RatioLimits(tree, area, nil, c); !ok {
		t.Fatal("the terminal's own minimum refused an 800 point split")
	}
}

// Closing a leaf releases only the images no other leaf still shows (section 9):
// two leaves on one screenshot, the close of one, and the picture stays.
func TestClosingALeafKeepsMediaAnotherLeafShows(t *testing.T) {
	resetMediaHoldings()
	resetMediaCache()
	t.Cleanup(func() {
		resetMediaHoldings()
		resetMediaCache()
	})
	ref := "asset://screenshots/two-leaves.png"
	storeMedia(ref, media{bytes: 1})
	retainMedia("conversation-1", []string{ref})
	retainMedia("conversation-2", []string{ref})
	releaseMedia("conversation-1")
	if !hasMedia(ref) {
		t.Fatal("closing one leaf dropped an image another leaf still shows")
	}
	if !mediaRetainedBy(ref) {
		t.Fatal("the remaining leaf lost its claim on the image")
	}
	releaseMedia("conversation-2")
	if hasMedia(ref) {
		t.Fatal("the image stayed cached after its last leaf closed")
	}
	if mediaRetainedBy(ref) {
		t.Fatal("an unclaimed image kept a holder")
	}
}

// Eviction never takes an image a leaf is still showing: letting it go would
// blank a picture the user is looking at.
func TestEvictionSkipsImagesALeafShows(t *testing.T) {
	resetMediaHoldings()
	resetMediaCache()
	t.Cleanup(func() {
		resetMediaHoldings()
		resetMediaCache()
	})
	held := "asset://screenshots/first.png"
	storeMedia(held, media{bytes: 1})
	retainMedia("conversation-1", []string{held})
	for i := 0; i < mediaCacheLimit+4; i++ {
		storeMedia(fmt.Sprintf("asset://screenshots/%d.png", i), media{bytes: 1})
	}
	if !hasMedia(held) {
		t.Fatal("eviction took an image a leaf was still showing")
	}
}

// Each leaf keeps its own scroll, and closing a leaf discards only its own:
// switching back to a leaf finds its position, not the other's (section 10).
func TestEachLeafKeepsItsOwnScroll(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	firstID := a.state.Sessions[0].ID
	first, second := leaves[0].ID, leaves[1].ID
	if a.paneScroll(first) == a.paneScroll(second) {
		t.Fatal("two leaves share one scroll")
	}
	// Enough history that leaving the tail is a real move.
	for i := 0; i < 24; i++ {
		a.state.Messages[firstID] = append(a.state.Messages[firstID], contracts.Message{
			ID: fmt.Sprintf("scroll-fill-%d", i), SessionID: firstID, Role: "assistant", TurnID: "scroll-fill",
			Blocks: []contracts.Block{{ID: fmt.Sprintf("scroll-fill-block-%d", i), Kind: "text", Text: fmt.Sprintf("SCROLL LINE %02d", i)}},
		})
	}
	a.state.Revision++
	a.publishTranscriptUpdates()
	a.activatePane(first)
	tt.Frame()
	scroll := a.paneScroll(first)
	scroll.jump(0, s.Start, false)
	tt.Frame()
	tt.Frame()
	if scroll.viewport().atEnd {
		t.Fatal("the leaf stayed at its tail after being sent to its start")
	}
	// The other leaf is a conversation of its own: it renders with its own
	// scroll and starts following its own tail.
	a.activatePane(second)
	tt.Frame()
	if got := a.paneScroll(second); got == scroll {
		t.Fatal("the activated leaf rendered with the other leaf's scroll")
	}
	if !a.paneScroll(second).viewport().atEnd {
		t.Fatal("the activated leaf did not start at its own tail")
	}
	// Coming back finds the position the first leaf was left at.
	a.activatePane(first)
	tt.Frame()
	if scroll.viewport().atEnd {
		t.Fatal("returning to the leaf lost its position")
	}
	if _, ok := tt.Find("SCROLL LINE 00"); !ok {
		t.Fatal("the leaf did not render at its own position")
	}
	a.closePane(first)
	if _, ok := a.paneScrolls[first]; ok {
		t.Fatal("closing a leaf kept its scroll state")
	}
}

// openConversationLeaves opens n conversation leaves in a conversation column
// that has no sidebar, and returns their leaves in window order.
func openConversationLeaves(t *testing.T, n int, width, height float32) (*App, *ui.Tester, []worklayout.Leaf) {
	t.Helper()
	a := testApp(t)
	for len(a.state.Sessions) < n {
		addDesktopSession(t, a, a.projectID, fmt.Sprintf("Conversation %d", len(a.state.Sessions)+1))
	}
	ids := make([]string, n)
	for i, session := range a.state.Sessions {
		ids[i] = session.ID
	}
	for _, id := range ids {
		sendDesktopMessage(t, a, id, "Read the project files")
	}
	a.sidebar, a.right, a.files = false, false, false
	tt := ui.NewTester(a.View, width, height)
	tt.Frame()
	a.selectSession(ids[0])
	for i := 1; i < n; i++ {
		// Every pair splits the roomiest leaf, so four leaves fit where
		// repeated halves of one leaf would not.
		target := a.roomiestPane()
		if _, ok := a.splitPane(target, worklayout.SideRight, ids[i]); !ok {
			t.Fatalf("leaf %d did not fit beside %s", i, target)
		}
		a.selectSession(ids[i])
		tt.Frame()
	}
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != n {
		t.Fatalf("opened %d leaves, want %d", len(leaves), n)
	}
	return a, tt, leaves
}

// conversationSeamCount is how many conversation dividers are on screen.
func conversationSeamCount(tt *ui.Tester) int {
	count := 0
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleSplitter && info.Name == "Conversation divider" {
			count++
		}
	}
	return count
}

// Three and four conversation leaves tile the column without a gap, expose one
// divider per pair, and keep every leaf's own width above its minimum.
func TestConversationRegionThreeAndFourLeaves(t *testing.T) {
	for _, n := range []int{3, 4} {
		t.Run(fmt.Sprintf("%d leaves", n), func(t *testing.T) {
			a, tt, leaves := openConversationLeaves(t, n, 2000, 880)
			area := a.conversationArea()
			rects := worklayout.Layout(a.paneRegion().tree, area)
			total := float64(0)
			for _, leaf := range leaves {
				rect, ok := rects[leaf.ID]
				if !ok {
					t.Fatalf("leaf %s has no rect", leaf.ID)
				}
				if rect.W < worklayout.SessionMinWidth-.5 {
					t.Fatalf("leaf %s is %g wide, under the minimum", leaf.ID, rect.W)
				}
				total += rect.W
			}
			if math.Abs(total-area.W) > .5 {
				t.Fatalf("the leaves tile %g of %g", total, area.W)
			}
			// Edges meet: each leaf starts where the previous one ends.
			for i := 1; i < len(leaves); i++ {
				if rects[leaves[i].ID].X != rects[leaves[i-1].ID].Right() {
					t.Fatalf("leaf %d starts at %g, the previous ends at %g",
						i, rects[leaves[i].ID].X, rects[leaves[i-1].ID].Right())
				}
			}
			if got := conversationSeamCount(tt); got != n-1 {
				t.Fatalf("the region exposes %d dividers, want %d", got, n-1)
			}
			// A window that cannot hold the leaves shows one alone.
			tt.Resize(700, 700)
			tt.Frame()
			if worklayout.Leaves(a.paneRegion().tree)[0].ID != leaves[0].ID {
				t.Fatal("degrading reordered the tree")
			}
			if got := conversationSeamCount(tt); got != 0 {
				t.Fatalf("the degraded column kept %d dividers", got)
			}
			tt.Resize(2000, 880)
			tt.Frame()
			if got := conversationSeamCount(tt); got != n-1 {
				t.Fatalf("widening restored %d dividers, want %d", got, n-1)
			}
		})
	}
}

// A drag that crosses many steps keeps the leaves tiling the column, with no
// jump and no overlap: the geometry is derived from the pointer's travel from
// where the gesture started, not from the previous frame.
func TestContinuousSeamDragStaysStable(t *testing.T) {
	a, tt, leaves := openConversationLeaves(t, 3, 1600, 880)
	divider, ok := tt.Find("Conversation divider")
	if !ok {
		t.Fatal("the conversation seam has no handle")
	}
	area := a.conversationArea()
	start := divider.Center()
	tt.Press(start, 0)
	previous := float64(0)
	for i := 1; i <= 20; i++ {
		tt.MoveTo(ui.Point{X: start.X + float32(i*12), Y: start.Y})
		rects := worklayout.Layout(a.paneRegion().tree, area)
		first := rects[leaves[0].ID].W
		// A step never narrows the leaf it moves: a pointer that reached the
		// limit holds it instead of bouncing back and forth.
		if i > 1 && first < previous-1e-9 {
			t.Fatalf("step %d: the first leaf narrowed to %g from %g", i, first, previous)
		}
		previous = first
		total := float64(0)
		for _, leaf := range leaves {
			rect := rects[leaf.ID]
			if rect.W < worklayout.SessionMinWidth-.5 {
				t.Fatalf("step %d: leaf %s fell to %g", i, leaf.ID, rect.W)
			}
			total += rect.W
		}
		if math.Abs(total-area.W) > .5 {
			t.Fatalf("step %d: the leaves tile %g of %g", i, total, area.W)
		}
		for j := 1; j < len(leaves); j++ {
			if rects[leaves[j].ID].X != rects[leaves[j-1].ID].Right() {
				t.Fatalf("step %d: a gap opened before leaf %d", i, j)
			}
		}
	}
	tt.Release(ui.Point{X: start.X + 240, Y: start.Y})
	if _, ok := a.state.Settings.WorkspaceLayouts[a.projectID]; !ok {
		t.Fatal("the drag did not save on release")
	}
}

// The region draws with a large system text scale: the headers and the divider
// keep their places and nothing overlaps.
func TestConversationRegionAtLargeText(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	a.sidebar = false
	tt := ui.NewTesterWith(a.View, 1600, 880, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 2}})
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("large text opened %d leaves", len(leaves))
	}
	rects := worklayout.Layout(a.paneRegion().tree, a.conversationArea())
	if rects[leaves[1].ID].X != rects[leaves[0].ID].Right() {
		t.Fatal("the scaled headers opened a gap between the leaves")
	}
	if got := conversationSeamCount(tt); got != 1 {
		t.Fatalf("large text exposes %d dividers", got)
	}
	for _, leaf := range leaves {
		title := a.paneTitle(a.sessionOfLeaf(leaf.ID), true)
		if _, ok := tt.Find(paneCloseName(title)); !ok {
			t.Fatalf("leaf %s lost its header at 2x text", leaf.ID)
		}
	}
}

// The new-conversation canvas belongs to the project the canvas target
// remembered: returning to it from another project's conversation is a project
// switch like the picker's, so the window lands on that project's own tree and
// neither project's saved layout is written over the other's (section 9).
func TestCanvasReturnRestoresTheProjectLayout(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	secondProjectID := addDesktopProject(t, a)
	otherID := addDesktopSession(t, a, secondProjectID, "Other conversation")
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	// Starting on the fieldnotes canvas and opening its two conversations
	// remembers fieldnotes as the canvas target and saves its two leaves.
	a.selectSession(firstID)
	tt.Frame()
	a.openSessionBeside(secondID)
	tt.Frame()
	if a.projectID != projectID {
		t.Fatalf("the fixture started on project %q, want fieldnotes", a.projectID)
	}
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("fieldnotes opened %d leaves, want 2", len(leaves))
	}
	// Picking gcode's conversation leaves fieldnotes with the two-leaf tree
	// it showed, saved under fieldnotes' own key.
	a.selectSession(otherID)
	tt.Frame()
	if a.projectID != secondProjectID {
		t.Fatalf("selecting gcode's conversation stayed on %q", a.projectID)
	}
	left, ok := a.state.Settings.WorkspaceLayouts[projectID]
	if !ok {
		t.Fatal("leaving fieldnotes saved no layout")
	}
	if tree := mustDecode(t, left); len(worklayout.Leaves(tree)) != 2 {
		t.Fatalf("fieldnotes saved %d leaves when the window left it, want 2", len(worklayout.Leaves(tree)))
	}
	if _, layout, ok := decodePaneLayout(left.Root); !ok || layout.sessions[leaves[0].ID] != firstID || layout.sessions[leaves[1].ID] != secondID {
		t.Fatalf("leaving fieldnotes saved conversations %v, want chat-0 and chat-1", layout.sessions)
	}
	// Returning to the canvas leaves both project conversations intact.
	a.selectSession("")
	tt.Frame()
	if a.projectID != projectID {
		t.Fatalf("the canvas returned to project %q, want fieldnotes", a.projectID)
	}
	if a.sessionID != "" {
		t.Fatalf("the canvas kept session %q selected", a.sessionID)
	}
	back := worklayout.Leaves(a.paneRegion().tree)
	if len(back) != 2 || back[0].ID != leaves[0].ID || back[1].ID != leaves[1].ID {
		t.Fatalf("the canvas drew leaves %v on fieldnotes, want fieldnotes' %v", back, leaves)
	}
	if got := a.paneSession(back[0].ID); got != firstID {
		t.Fatalf("the canvas replaced leaf %s's conversation with %q, want chat-0", back[0].ID, got)
	}
	if got := a.paneSession(back[1].ID); got != secondID || a.splitPanesVisible() {
		t.Fatalf("canvas changed or exposed the saved split: %q", got)
	}
	// gcode keeps the single leaf it showed, and going back to the canvas
	// did not rewrite fieldnotes' stored conversations.
	right, ok := a.state.Settings.WorkspaceLayouts[secondProjectID]
	if !ok {
		t.Fatal("leaving gcode for the canvas saved no layout")
	}
	if tree := mustDecode(t, right); len(worklayout.Leaves(tree)) != 1 {
		t.Fatalf("gcode saved %d leaves, want the single leaf it showed", len(worklayout.Leaves(tree)))
	}
	kept, ok := a.state.Settings.WorkspaceLayouts[projectID]
	if !ok {
		t.Fatal("returning to the canvas dropped fieldnotes' layout")
	}
	if _, layout, ok := decodePaneLayout(kept.Root); !ok || layout.sessions[leaves[0].ID] != firstID || layout.sessions[leaves[1].ID] != secondID {
		t.Fatalf("returning to the canvas rewrote fieldnotes' saved conversations: %v", layout.sessions)
	}
	// Picking a project for a new draft loads its layout without showing it.
	a.selectComposerProject(projectBy(t, a, secondProjectID))
	tt.Frame()
	if a.projectID != secondProjectID || a.sessionID != "" || a.splitPanesVisible() {
		t.Fatalf("picker left the canvas: project=%q session=%q", a.projectID, a.sessionID)
	}
	opened := worklayout.Leaves(a.paneRegion().tree)
	if len(opened) != 1 || a.paneSession(opened[0].ID) != otherID {
		t.Fatalf("gcode opened %v, want its single chat-6 leaf", opened)
	}
	a.selectComposerProject(projectBy(t, a, projectID))
	tt.Frame()
	if a.sessionID != "" || a.splitPanesVisible() || len(worklayout.Leaves(a.paneShownTree(a.panes.tree))) != 1 {
		t.Fatal("selecting a project with a split left the canvas")
	}
	final, ok := a.state.Settings.WorkspaceLayouts[projectID]
	if !ok {
		t.Fatal("switching to gcode dropped fieldnotes' layout")
	}
	tree, layout, ok := decodePaneLayout(final.Root)
	if !ok || len(worklayout.Leaves(tree)) != 2 {
		t.Fatalf("switching to gcode wrote %v under fieldnotes' key, want fieldnotes' two leaves", tree)
	}
	if layout.sessions[leaves[0].ID] != firstID {
		t.Fatalf("switching to gcode lost fieldnotes' chat-0 leaf: %v", layout.sessions)
	}
}

// A pending save for a project the host deleted is dropped when the apply
// flushes instead of bringing the deleted entry back (section 9).
func TestFlushDropsPendingLayoutForDeletedProject(t *testing.T) {
	a := testApp(t)
	layout := contracts.WorkspaceLayout{
		Version: contracts.WorkspaceLayoutVersion,
		Root:    encodePaneLayout(layoutTree(), layoutSessions()),
		Active:  "conversation-1",
	}
	a.paneSavePending = map[string]contracts.WorkspaceLayout{"retired": layout}
	a.flushPaneLayoutSaves()
	if len(a.paneSavePending) != 0 {
		t.Fatalf("the flush left %d layout saves pending", len(a.paneSavePending))
	}
	if _, ok := a.state.Settings.WorkspaceLayouts["retired"]; ok {
		t.Fatal("a pending save for a deleted project reached the store")
	}
}

// Switching away from a project the host no longer lists writes neither its
// layout nor an empty default entry for the project entered (section 9).
func TestDeletedProjectIsNotSavedByLayoutSwitch(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	secondProjectID := addDesktopProject(t, a)
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	if a.projectID != projectID {
		t.Fatalf("fixture is on project %q, want fieldnotes", a.projectID)
	}
	desktopExecute(t, a.service, contracts.DeleteProject{ID: projectID})
	persisted := desktopSnapshot(t, a.service)
	a.state.Projects = persisted.Projects
	a.state.Settings.WorkspaceLayouts = map[string]contracts.WorkspaceLayout{}
	a.switchPaneLayout(secondProjectID, true)
	tt.Frame()
	if _, ok := desktopSnapshot(t, a.service).Settings.WorkspaceLayouts[projectID]; ok {
		t.Fatal("switching away from a deleted project wrote its layout")
	}
	if _, ok := a.state.Settings.WorkspaceLayouts[projectID]; ok {
		t.Fatal("switching away from a deleted project wrote its layout")
	}
	if _, ok := a.state.Settings.WorkspaceLayouts[secondProjectID]; ok {
		t.Fatal("switching to a project on its default canvas wrote a layout entry")
	}
}

// Deleting the window's project inside an applied snapshot takes its layout
// with it (section 9): the save held back for the project being left is
// dropped when the apply ends, and the fallback project the canvas lands on
// gains no entry of its own.
func TestDeletedProjectInsideApplyDropsItsLayout(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondProjectID := addDesktopProject(t, a)
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	// Choosing a conversation from fieldnotes' canvas remembers fieldnotes as
	// the canvas target; the snapshot then removes that project and its chats.
	a.selectSession(firstID)
	tt.Frame()
	for _, session := range a.state.Sessions {
		if session.ProjectID == projectID {
			desktopExecute(t, a.service, contracts.DeleteSession{ID: session.ID})
		}
	}
	desktopExecute(t, a.service, contracts.DeleteProject{ID: projectID})
	next := desktopSnapshot(t, a.service)
	a.apply(next)
	tt.Frame()
	if a.projectID != secondProjectID {
		t.Fatalf("the deleted project's snapshot landed on %q, want the gcode fallback", a.projectID)
	}
	if len(a.paneSavePending) != 0 {
		t.Fatalf("the apply left %d layout saves pending", len(a.paneSavePending))
	}
	if _, ok := a.state.Settings.WorkspaceLayouts[projectID]; ok {
		t.Fatal("the deleted project kept a layout entry")
	}
	if _, ok := a.state.Settings.WorkspaceLayouts[secondProjectID]; ok {
		t.Fatal("leaving the deleted project wrote a layout for the fallback project")
	}
}

// When the same snapshot that deletes the window's project also carries a
// project created from the picker, the created project opens on its canvas
// and neither the deleted project nor the fallback gains a layout entry.
func TestDeletedProjectInsideApplyWithCreatedProjectWritesNoLayouts(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tt.Frame()
	request := contracts.ProjectCreate{DeviceID: "local", Path: t.TempDir(), Name: "Created After Delete"}
	desktopExecute(t, a.service, contracts.DeleteProject{ID: a.projectID})
	desktopExecute(t, a.service, contracts.CreateProject{ID: "create", ProjectCreate: &request})
	a.newProject.submission, a.newProject.submissionID = &request, "create"
	a.projectDialogSignal().Set(true)
	a.projectCommandFinished(contracts.CreateProject{ID: "create", ProjectCreate: &request}, nil)
	next := desktopSnapshot(t, a.service)
	project := next.Projects[len(next.Projects)-1]
	a.apply(next)
	tt.Frame()
	if a.projectID != project.ID || a.sessionID != "" {
		t.Fatalf("the applied snapshot did not open the created project's canvas: project=%q session=%q", a.projectID, a.sessionID)
	}
	if len(a.paneSavePending) != 0 {
		t.Fatalf("the apply left %d layout saves pending", len(a.paneSavePending))
	}
	if len(a.state.Settings.WorkspaceLayouts) != 0 {
		t.Fatalf("the apply stored layouts for projects nobody arranged: %+v", a.state.Settings.WorkspaceLayouts)
	}
}

// A settings save hands the worker its own copy of the project layouts: the
// window keeps editing live layout trees while the queued command carries the
// arrangement the save asked for (section 9).
func TestSaveSettingsCommandOwnsWorkspaceLayouts(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	secondProjectID := addDesktopProject(t, a)
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	liveMap := a.state.Settings.WorkspaceLayouts
	live, ok := liveMap[projectID]
	if !ok || live.Root.First == nil {
		t.Fatalf("fixture saved no split layout: %+v", live)
	}
	holdDesktopJobs(t, a)
	a.saveSettings()
	var settings *contracts.Settings
	for i := range queuedOperations[contracts.UpdateSettings](a) {
		if queuedOperations[contracts.UpdateSettings](a)[i].Settings != nil {
			settings = queuedOperations[contracts.UpdateSettings](a)[i].Settings
		}
	}
	if settings == nil {
		t.Fatal("saveSettings queued no settings command")
	}
	queued, ok := settings.WorkspaceLayouts[projectID]
	if !ok || queued.Root.First == nil {
		t.Fatalf("the queued command carried no layout for fieldnotes: %+v", settings.WorkspaceLayouts)
	}
	if queued.Root.First == live.Root.First {
		t.Fatal("the queued command shares the live layout tree")
	}
	live.Root.First.Pane = "conversation-edited"
	liveMap[secondProjectID] = queued
	if queued.Root.First.Pane != "conversation-1" {
		t.Fatalf("editing the live tree reached the queued command: %q", queued.Root.First.Pane)
	}
	if _, ok := settings.WorkspaceLayouts[secondProjectID]; ok {
		t.Fatal("adding to the live map reached the queued command")
	}
}

func TestCanvasKeepsSplitDraftsAndRejectsLayoutCommands(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	t.Cleanup(tt.Close)
	first, second := a.sessionOfLeaf(leaves[0].ID), a.sessionOfLeaf(leaves[1].ID)
	if err := tt.Focus("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("keep second draft")
	tt.Frame()
	undo := len(a.paneUndo)
	a.newProjectConversation(a.projectID)
	tt.Frame()
	for _, width := range []float32{1600, 600, 1600} {
		tt.Resize(width, 880)
		tt.Frame()
		if _, ok := tt.Find("Message"); !ok || a.sessionID != "" || a.splitPanesVisible() {
			t.Fatalf("missing standalone new conversation at width %v", width)
		}
		for _, session := range []contracts.Session{first, second} {
			if _, ok := tt.Find(paneCloseName(session.Title)); ok {
				t.Fatalf("canvas exposes %q", session.Title)
			}
		}
	}
	for _, query := range []string{"", "open on the right", "move", "undo"} {
		var rows []paletteRow
		a.palettePaneRows(&rows, "Layout", query)
		for _, row := range rows {
			if !strings.HasPrefix(row.command, "pane:reference:") {
				t.Fatalf("canvas offered %q", row.command)
			}
		}
	}
	a.openSessionBeside(first.ID)
	a.focusPaneBy(1)
	if a.undoPaneLayout(nil) || a.runPaneCommand(nil, "pane:workspace") || a.sessionID != "" || len(a.paneUndo) != undo {
		t.Fatal("layout command changed the canvas")
	}
	if !a.runPaneCommand(nil, "pane:reference:"+first.ID) || !promptHasReference(a.draft, contracts.PromptReference{Kind: "session", ID: first.ID}) {
		t.Fatal("canvas did not receive the reference")
	}
	a.selectSession(second.ID)
	tt.Frame()
	if a.draft != "keep second draft" || !a.splitPanesVisible() || a.paneSession(leaves[0].ID) != first.ID {
		t.Fatalf("returning from canvas changed split or draft %q", a.draft)
	}
	if _, ok := a.splitPane(leaves[0].ID, worklayout.SideRight, ""); ok {
		t.Fatal("an empty conversation opened as a split")
	}
}

func TestCanvasCannotBeRestoredBesideAConversation(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	t.Cleanup(tt.Close)
	a.savePaneLayout()
	entry := a.state.Settings.WorkspaceLayouts[a.projectID]
	first := a.paneSession(leaves[0].ID)
	entry.Root.Second.Session = ""
	entry.Active = entry.Root.Second.Pane
	a.state.Settings.WorkspaceLayouts[a.projectID] = entry
	a.loadPaneLayout(a.projectID, true)
	tt.Frame()
	if a.sessionID != first || a.panes.active != leaves[0].ID || len(worklayout.Leaves(a.panes.tree)) != 1 {
		t.Fatal("an empty pane displaced the saved conversation")
	}
}

func TestFirstProjectRestoresSplitBeforeSwitch(t *testing.T) {
	a := testApp(t)
	project := a.projectID
	first, second := a.state.Sessions[0].ID, a.state.Sessions[1].ID
	other := addDesktopProject(t, a)
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(first)
	a.openSessionBeside(second)
	tt.Frame()
	a.savePaneLayout()
	if len(worklayout.Leaves(a.paneRegion().tree)) != 2 {
		t.Fatal("no original split")
	}
	reopened, err := NewWithOptions(a.service, Options{KeepServiceOpen: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	ui.NewTester(reopened.View, 1600, 880).Frame()
	if reopened.projectID != project || len(worklayout.Leaves(reopened.paneRegion().tree)) != 2 || reopened.paneRegion().active != a.paneRegion().active {
		t.Fatalf("initial layout %s active %s want %s active %s loaded %+v original %+v", reopened.projectID, reopened.paneRegion().active, project, a.paneRegion().active, reopened.state.Settings.WorkspaceLayouts[project], a.state.Settings.WorkspaceLayouts[project])
	}
	reopened.selectComposerProject(projectBy(t, reopened, other))
	snap, err := a.service.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(worklayout.Leaves(mustDecode(t, snap.Settings.WorkspaceLayouts[project]))) != 2 {
		t.Fatal("switch erased first project split")
	}
}
