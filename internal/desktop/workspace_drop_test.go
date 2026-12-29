package desktop

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// sidebarGripName is the fixture language's name of a row's split grip.
func sidebarGripName(title string) string { return "Open conversation in a split " + title }

// moveGrip grabs a sidebar row's split grip: the pointer rests on the row first,
// because the grip is a hover affordance.
func sidebarGrip(t *testing.T, tt *ui.Tester, title string) ui.Point {
	t.Helper()
	row, ok := tt.Find(title)
	if !ok {
		t.Fatalf("sidebar row %q missing", title)
	}
	tt.MoveTo(row.Center())
	tt.Frame()
	grip, ok := tt.Find(sidebarGripName(title))
	if !ok {
		t.Fatalf("sidebar grip %q missing", title)
	}
	return grip.Center()
}

// paneGrip grabs one leaf's header grip.
func paneGrip(t *testing.T, tt *ui.Tester, title string) ui.Point {
	t.Helper()
	grip, ok := tt.Find(paneGripName(title))
	if !ok {
		t.Fatalf("leaf grip %q missing", title)
	}
	return grip.Center()
}

// tcPaneDrag presses at from, moves past where a drag starts, to to, and lets go
// there, as a held pointer does.
func tcPaneDrag(tt *ui.Tester, from, to ui.Point) {
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
}

func (a *App) paneWindowRect(rect worklayout.Rect) worklayout.Rect {
	chat := a.liveFrame().Rects[columnChat]
	const gap = float64(design.WorkspaceGap)
	return worklayout.Rect{X: chat.X + rect.X + gap/2, Y: chat.Y + rect.Y + float64(a.shellBand) + gap/2, W: rect.W - gap, H: rect.H - gap - float64(a.shellBand)}
}

func paneLeafBox(a *App, id worklayout.PaneID) worklayout.Rect {
	return a.paneWindowRect(worklayout.Layout(a.paneRegion().tree, a.conversationArea())[id])
}

// conversationAreaBox is the region's box on screen, where a center drop lands
// between the header rows of two leaves.
func conversationAreaBox(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	chat, ok := tt.Find("Conversation pane")
	if !ok {
		t.Fatal("conversation pane missing")
	}
	return chat
}

// A session dropped in a leaf's middle arrives as one reference chip: the
// sidebar's payload and the composer's draft meet in the shared layer, and the
// conversation is not opened a second time.
func TestSidebarGripDropInsertsAReference(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(firstID)
	tt.Frame()
	row, _ := a.sessionByID(secondID)
	area := conversationAreaBox(t, tt)
	tcPaneDrag(tt, sidebarGrip(t, tt, row.Title), area.Center())
	ref := contracts.PromptReference{Kind: "session", ID: secondID, Label: row.Title}
	if !promptHasReference(a.draft, ref) {
		t.Fatalf("draft %q carries no session reference", a.draft)
	}
	if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 1 {
		t.Fatalf("a center drop split the leaf into %d", len(leaves))
	}
	if a.sessionID != firstID {
		t.Fatalf("the drop moved the focus to %q", a.sessionID)
	}
}

// A second drop of the same reference lights the chip it already has instead of
// adding a second one (section 8).
func TestRepeatedReferenceFlashesInsteadOfDuplicating(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(firstID)
	tt.Frame()
	row, _ := a.sessionByID(secondID)
	area := conversationAreaBox(t, tt)
	tcPaneDrag(tt, sidebarGrip(t, tt, row.Title), area.Center())
	first := a.draft
	tcPaneDrag(tt, sidebarGrip(t, tt, row.Title), area.Center())
	if a.draft != first {
		t.Fatalf("the second drop changed the draft: %q", a.draft)
	}
	ref := contracts.PromptReference{Kind: "session", ID: secondID, Label: row.Title}
	if a.promptFlash.markdown != ref.Markdown() || a.promptFlash.session != firstID {
		t.Fatalf("the repeated reference did not light the active leaf's chip: %+v", a.promptFlash)
	}
	tt.Advance(promptFlashFor + 50*time.Millisecond)
	if a.promptFlash.markdown != "" {
		t.Fatal("the chip stayed lit")
	}
}

// A session dropped on a leaf's edge opens beside it (section 6).
func TestEdgeDropSplitsTheConversationLeaf(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(firstID)
	tt.Frame()
	row, _ := a.sessionByID(secondID)
	area := conversationAreaBox(t, tt)
	// The left band: a fifth of the leaf's width from its edge.
	to := ui.Point{X: area.X + area.W/5, Y: area.Center().Y}
	tcPaneDrag(tt, sidebarGrip(t, tt, row.Title), to)
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("edge drop left %d leaves, want 2", len(leaves))
	}
	if a.paneSession(leaves[0].ID) != secondID {
		t.Fatalf("the new leaf shows %q, want chat-1 on the left", a.paneSession(leaves[0].ID))
	}
	if a.paneSession(leaves[1].ID) != firstID {
		t.Fatalf("the original leaf shows %q, want chat-0", a.paneSession(leaves[1].ID))
	}
	if a.sessionID != secondID {
		t.Fatalf("the focus stayed on %q, want the opened conversation", a.sessionID)
	}
}

// Dragging an open conversation's header moves its leaf: the same gesture never
// makes a second copy of one conversation (sections 1 and 7).
func TestHeaderDropMovesTheOpenConversation(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	first, second := leaves[0], leaves[1]
	firstTitle := a.paneTitle(a.sessionOfLeaf(first.ID), true)
	secondTitle := a.paneTitle(a.sessionOfLeaf(second.ID), true)
	secondBox := paneLeafBox(a, second.ID)
	to := ui.Point{X: float32(secondBox.Right()) - 2, Y: float32(secondBox.Y) + float32(secondBox.H)/2}
	tcPaneDrag(tt, paneGrip(t, tt, firstTitle), to)
	after := worklayout.Leaves(a.paneRegion().tree)
	if len(after) != 2 {
		t.Fatalf("the move left %d leaves, want 2", len(after))
	}
	sessions := map[string]int{}
	for _, leaf := range after {
		sessions[a.paneSession(leaf.ID)]++
	}
	for session, count := range sessions {
		if count != 1 {
			t.Fatalf("conversation %q sits in %d leaves", session, count)
		}
	}
	if after[1].ID != first.ID {
		t.Fatalf("the moved leaf is %v, want its own identity beside %v at the right edge", after, secondTitle)
	}
	if a.paneSession(after[0].ID) != a.paneSession(second.ID) {
		t.Fatalf("the target leaf left its place: %v", after)
	}
}

// The preview waits for the pointer to settle: a leaf crossed on the way
// elsewhere never flashes one (section 6).
func TestPreviewWaitsBeforeShowing(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tt.Frame()
	row, _ := a.sessionByID(secondID)
	area := conversationAreaBox(t, tt)
	from := sidebarGrip(t, tt, row.Title)
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(area.Center())
	if drop := a.paneDrop(); !drop.Active || drop.Target == "" || drop.Visible {
		t.Fatalf("preview showed at once: %+v", drop)
	}
	tt.Frame()
	tt.Advance(paneDropDelay + 60*time.Millisecond)
	if drop := a.paneDrop(); !drop.Visible {
		t.Fatalf("preview never showed: %+v", drop)
	}
	if drop := a.paneDrop(); drop.Zone != worklayout.ZoneCenter || drop.Disabled {
		t.Fatalf("center preview = %+v, want an enabled center zone", drop)
	}
	tt.Release(area.Center())
	if drop := a.paneDrop(); drop.Active || drop.Target != "" {
		t.Fatalf("the drop left a preview behind: %+v", drop)
	}
}

// Escape gives the drag up: no reference arrives and the layout is untouched.
func TestEscCancelThePaneDrag(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tt.Frame()
	row, _ := a.sessionByID(secondID)
	area := conversationAreaBox(t, tt)
	before := a.draft
	from := sidebarGrip(t, tt, row.Title)
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(area.Center())
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Release(area.Center())
	if a.draft != before {
		t.Fatalf("Escape still inserted a reference: %q", a.draft)
	}
	if drop := a.paneDrop(); drop.Active || drop.Target != "" {
		t.Fatalf("Escape left a preview behind: %+v", drop)
	}
	if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 1 {
		t.Fatalf("Escape changed the layout: %+v", leaves)
	}
}

// A center drop fills the leaf it landed on, not the leaf that holds the focus:
// the chip waits in that conversation's draft and the keyboard stays where the
// user left it (section 8).
func TestCenterDropFillsTheTargetLeavesDraft(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	thirdID := addDesktopSession(t, a, a.projectID, "Third conversation")
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("fixture opened %d leaves", len(leaves))
	}
	active, quiet := activeAndInactive(a.paneRegion(), leaves)
	quietSession := a.paneSession(quiet)
	if quietSession == a.sessionID {
		t.Fatal("the fixture kept the focus on the leaf the drop targets")
	}
	a.sessionStates[quietSession] = sessionViewState{Draft: "quiet draft"}
	a.draft = "focused draft"
	tt.Frame()
	row, _ := a.sessionByID(thirdID)
	box := paneLeafBox(a, quiet)
	target := ui.Point{X: float32(box.X) + float32(box.W)/2, Y: float32(box.Y) + float32(box.H)/2}
	tcPaneDrag(tt, sidebarGrip(t, tt, row.Title), target)
	ref := contracts.PromptReference{Kind: "session", ID: thirdID, Label: row.Title}
	if kept := a.sessionStates[quietSession].Draft; !promptHasReference(kept, ref) {
		t.Fatalf("the drop left the target's draft %q", kept)
	}
	if a.sessionID != a.paneSession(active) || a.draft != "focused draft" {
		t.Fatalf("the drop moved the focus: session=%q draft=%q", a.sessionID, a.draft)
	}
	if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 2 {
		t.Fatalf("a center drop split the region: %v", leaves)
	}
	// Switching to the target leaf shows the reference in its composer: the
	// chip is already in the editor, not only in the stored draft.
	quietTitle := a.paneTitle(a.sessionOfLeaf(quiet), true)
	if err := tt.Click("Open conversation " + quietTitle); err != nil {
		t.Fatalf("the target leaf's title is not pressable: %v", err)
	}
	tt.Frame()
	if a.sessionID != quietSession {
		t.Fatalf("switching to the target leaf selected %q, want %q", a.sessionID, quietSession)
	}
	if !promptHasReference(a.prompt.raw, ref) {
		t.Fatalf("the composer editor holds %q, want the reference %q", a.prompt.raw, ref.Markdown())
	}
	if display := a.promptDisplay(a.prompt.raw); !strings.Contains(display, row.Title) {
		t.Fatalf("the composer shows %q, want the reference label %q", display, row.Title)
	}
}

// A repeated reference dropped on an inactive leaf lights the chip it already
// has, as it does in the focused leaf, adds no second chip and leaves the
// focus where it was.
func TestRepeatedReferenceOnAnInactiveLeafFlashes(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	thirdID := addDesktopSession(t, a, a.projectID, "Third conversation")
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("fixture opened %d leaves", len(leaves))
	}
	_, quiet := activeAndInactive(a.paneRegion(), leaves)
	quietSession := a.paneSession(quiet)
	row, _ := a.sessionByID(thirdID)
	ref := contracts.PromptReference{Kind: "session", ID: thirdID, Label: row.Title}
	a.insertPaneReference(nil, quiet, ref)
	a.insertPaneReference(nil, a.paneRegion().active, ref)
	tt.Frame()
	tt.Advance(time.Second)
	focused, focusDraft := a.paneRegion().active, a.draft
	box := paneLeafBox(a, quiet)
	target := ui.Point{X: float32(box.X) + float32(box.W)/2, Y: float32(box.Y) + float32(box.H)/2}
	tcPaneDrag(tt, sidebarGrip(t, tt, row.Title), target)
	if got := a.sessionDraft(quietSession); got != ref.Markdown() {
		t.Fatalf("the repeated drop changed the target's draft to %q", got)
	}
	if a.promptFlash.markdown != ref.Markdown() || a.promptFlash.session != quietSession {
		t.Fatalf("the repeated drop on the inactive leaf did not highlight that leaf's editor: %+v", a.promptFlash)
	}
	// Compare the top borders while both drafts contain the same reference.
	border := func(r ui.Rect) [4]byte {
		c := tt.Image().RGBAAt(int(r.Center().X), int(r.Y))
		return [4]byte{c.R, c.G, c.B, c.A}
	}
	tt.Advance(200 * time.Millisecond)
	other := a.paneTranscript(quiet).composerBounds
	lit, unlit := border(other), border(a.composerSurface)
	tt.Advance(promptFlashFor)
	tt.Frame()
	if a.promptFlash.markdown != "" || lit == border(other) || unlit != border(a.composerSurface) {
		t.Fatalf("expected feedback only on receiving editor, target %v -> %v, focused %v -> %v", lit, border(other), unlit, border(a.composerSurface))
	}
	if a.paneRegion().active != focused || a.sessionID != a.paneSession(focused) || a.draft != focusDraft {
		t.Fatalf("a repeated drop moved the focus: leaf=%q session=%q draft=%q", a.paneRegion().active, a.sessionID, a.draft)
	}
	// Switching to that leaf shows the composer carrying the reference.
	quietTitle := a.paneTitle(a.sessionOfLeaf(quiet), true)
	if err := tt.Click("Open conversation " + quietTitle); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sessionID != quietSession {
		t.Fatalf("switching to the target leaf selected %q, want %q", a.sessionID, quietSession)
	}
	if !promptHasReference(a.prompt.raw, ref) || !strings.Contains(a.promptDisplay(a.prompt.raw), row.Title) {
		t.Fatalf("the composer holds %q, want the reference %q", a.prompt.raw, ref.Markdown())
	}
}

// A payload let go where nothing takes it bounces: the layout and the draft stay
// as they were.
func TestDropOverNothingBounces(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tt.Frame()
	row, _ := a.sessionByID(secondID)
	before := a.draft
	from := sidebarGrip(t, tt, row.Title)
	tcPaneDrag(tt, from, ui.Point{X: from.X + 4, Y: from.Y + 200})
	if a.draft != before {
		t.Fatalf("a drop over the sidebar inserted %q", a.draft)
	}
	if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 1 {
		t.Fatalf("a drop over the sidebar changed the layout")
	}
	if drop := a.paneDrop(); drop.Target != "" {
		t.Fatalf("a bounced drop kept a target: %+v", drop)
	}
}

// A leaf that cannot take half a split still shows the band, greyed, and honours
// nothing when it is dropped (sections 3 and 6).
func TestDisabledBandKeepsTheShape(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	thirdID := addDesktopSession(t, a, a.projectID, "Third conversation")
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	row, _ := a.sessionByID(thirdID)
	second := paneLeafBox(a, leaves[1].ID)
	// Two minimum conversations do not fit beside one another in this column, so
	// the side band has its shape and no meaning.
	to := ui.Point{X: float32(second.Right()) - 2, Y: float32(second.Y) + float32(second.H)/2}
	from := sidebarGrip(t, tt, row.Title)
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(to)
	if drop := a.paneDrop(); drop.Target != leaves[1].ID || drop.Zone != worklayout.ZoneRight || !drop.Disabled {
		t.Fatalf("side band = %+v, want a greyed right band", drop)
	}
	tt.Release(to)
	if after := worklayout.Leaves(a.paneRegion().tree); len(after) != 2 {
		t.Fatalf("a disabled band split the leaf into %d", len(after))
	}
}

// A bottom band stacks the leaf instead of putting it beside it: the region lays
// out both axes (section 3).
func TestBottomBandStacksTheLeaf(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	thirdID := addDesktopSession(t, a, a.projectID, "Third conversation")
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	row, _ := a.sessionByID(thirdID)
	second := paneLeafBox(a, leaves[1].ID)
	to := ui.Point{X: float32(second.X) + float32(second.W)/2, Y: float32(second.Bottom()) - 2}
	tcPaneDrag(tt, sidebarGrip(t, tt, row.Title), to)
	after := worklayout.Leaves(a.paneRegion().tree)
	if len(after) != 3 {
		t.Fatalf("bottom band left %d leaves, want 3", len(after))
	}
	sizes := worklayout.Layout(a.paneRegion().tree, a.conversationArea())
	if sizes[after[2].ID].Y <= sizes[after[1].ID].Y {
		t.Fatalf("the stacked leaf is not below its sibling: %+v", sizes)
	}
	if a.paneSession(after[2].ID) != thirdID {
		t.Fatalf("the stacked leaf shows %q, want chat-2", a.paneSession(after[2].ID))
	}
}

// A file dropped in a leaf's middle arrives as the file reference the picker's
// "@" items use, from the workbench's own drag type (section 7).
func TestFileDropInsertsAFileReference(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tt.Frame()
	leaf := worklayout.Leaves(a.paneRegion().tree)[0]
	a.applyPaneDrop(nil, filePaneDrag(workbench.FileDrag{ID: "file-1", ProjectID: projectID, Path: "internal/desktop/app.go"}), leaf, worklayout.ZoneCenter)
	ref := contracts.PromptReference{Kind: "file", ID: "internal/desktop/app.go", Label: "internal/desktop/app.go"}
	if !promptHasReference(a.draft, ref) {
		t.Fatalf("draft %q carries no file reference", a.draft)
	}
}

func TestFileDropAfterUndoOnNeverFocusedPanePreservesDraft(t *testing.T) {
	original, _, leaves := splitTestApp(t)
	_, quiet := activeAndInactive(original.paneRegion(), leaves)
	id := original.paneSession(quiet)
	original.savePaneLayout()
	path := filepath.Join(t.TempDir(), "drafts.json")
	const body = "  乙栏原文\n第二行"
	saved := OpenMessageDrafts(path)
	saved.set(id, body)
	saved.set(original.sessionID, "甲栏原文")
	if err := saved.flush(); err != nil {
		t.Fatal(err)
	}
	a, err := NewWithOptions(original.service, Options{KeepServiceOpen: true, MessageDrafts: OpenMessageDrafts(path)})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	if a.sessionID == id || a.draft != "甲栏原文" || a.paneSession(quiet) != id {
		t.Fatal("did not restore the saved split with the other pane active")
	}
	a.closePane(quiet)
	tt.Frame()
	if !a.undoPaneLayout(nil) {
		t.Fatal("could not undo closing the inactive pane")
	}
	tt.Frame()
	if _, parked := a.drafts[id]; parked || a.sessionStates[id].Messages == nil || a.sessionID == id {
		t.Fatal("expected only a remembered reading position for the inactive conversation")
	}
	file := workbench.FileDrag{ID: "file-1", ProjectID: a.projectID, Path: "internal/desktop/app.go"}
	a.applyPaneDrop(nil, filePaneDrag(file), conversationLeaf(quiet), worklayout.ZoneCenter)
	tt.Frame()
	ref := contracts.PromptReference{Kind: "file", ID: file.Path, Label: file.Path}
	want := body + " " + ref.Markdown()
	if a.draft != "甲栏原文" || a.sessionID != original.sessionID {
		t.Fatalf("drop touched the active conversation %q %q", a.sessionID, a.draft)
	}
	if err := tt.Click("Open conversation " + a.paneTitle(a.sessionOfLeaf(quiet), true)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sessionID != id || a.draft != want || a.prompt.raw != want {
		t.Errorf("focused draft = %q, editor = %q, want %q", a.draft, a.prompt.raw, want)
	}
	a.Close()
	if got := OpenMessageDrafts(path).get(id); got != want {
		t.Fatalf("disk draft = %q, want %q", got, want)
	}
}

// Leaving a leaf takes its preview with the pointer: a band or box left behind
// would say a drop still means something there.
func TestLeavingALeafClearsItsPreview(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tt.Frame()
	row, _ := a.sessionByID(secondID)
	area := conversationAreaBox(t, tt)
	from := sidebarGrip(t, tt, row.Title)
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(area.Center())
	tt.Frame()
	tt.Advance(paneDropDelay + 60*time.Millisecond)
	if drop := a.paneDrop(); !drop.Visible {
		t.Fatalf("no preview to leave: %+v", drop)
	}
	tt.MoveTo(ui.Point{X: from.X, Y: from.Y})
	tt.Frame()
	if drop := a.paneDrop(); drop.Visible || drop.Target != "" {
		t.Fatalf("the preview stayed after the pointer left: %+v", drop)
	}
	tt.Release(ui.Point{X: from.X, Y: from.Y})
}

// Leaving the composer clears the drop state's own target. The active leaf can
// change while a file is still in flight: looking at the active leaf instead
// of the target would miss the preview that was actually shown and leave it
// standing (section 6).
func TestComposerFileDropLeaveClearsItsTarget(t *testing.T) {
	a, _, leaves := splitWithFilesDock(t, 1900, 900)
	active := a.paneRegion().active
	other := leaves[0].ID
	if other == active {
		other = leaves[1].ID
	}
	held := active
	a.setPaneDrop(paneDrop{
		Active: true, Payload: worklayout.PayloadFile, Target: held,
		Zone: worklayout.ZoneCenter, Visible: true,
	})
	// The focus moves to the other leaf while the file is still held.
	a.activatePane(other)
	if a.paneRegion().active != other {
		t.Fatalf("active leaf=%q, want %q", a.paneRegion().active, other)
	}
	if got := a.paneDrop(); got.Target != held || !got.Active {
		t.Fatalf("moving the focus changed the held preview: %+v", got)
	}
	a.paneDragLeft(held)
	if got := a.paneDrop(); got.Active || got.Target != "" || got.Visible {
		t.Fatalf("leaving the composer kept the preview on %q: %+v", held, got)
	}
}

// A workbench file drag whose end never reached OnDragging (the frame gives up
// a drag whose source left the tree without calling it) must not leave the
// shell hiding its seam handles: the next input that ends or replaces the
// gesture settles the signal.
func TestStaleFileDragSettlesOnInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(t *testing.T, tt *ui.Tester)
	}{
		{"pointer release", func(_ *testing.T, tt *ui.Tester) { tt.Release(ui.Point{X: 1310, Y: 870}); tt.Frame() }},
		{"new press", func(_ *testing.T, tt *ui.Tester) { tt.Press(ui.Point{X: 1310, Y: 870}, 0) }},
		{"Escape", func(t *testing.T, tt *ui.Tester) {
			if err := tt.Focus("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEscape)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			tt := ui.NewTester(a.View, 1320, 880)
			tt.Frame()
			// The frame stopped reporting the drag without its closing false.
			a.setFileDragActive(true)
			if !a.seamPayloadActive() {
				t.Fatal("a held file drag did not hide the shell's seam handles")
			}
			tc.end(t, tt)
			if a.fileDragActiveSignal().Peek() || a.seamPayloadActive() {
				t.Fatalf("a stale file drag kept the seam handles hidden: active=%v payload=%v", a.fileDragActiveSignal().Peek(), a.seamPayloadActive())
			}
		})
	}
}

// A window that loses the focus while a workbench file drag is held never sees
// the release; the blur hook settles the drag so the shell's seam handles come
// back instead of staying hidden for good (section 4).
func TestWindowBlurClearsAFileDrag(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	a.setFileDragActive(true)
	if !a.fileDragActive() || !a.seamPayloadActive() {
		t.Fatal("a held file drag did not hide the shell's seam handles")
	}
	// The window's blur hook runs workbenchDragFocusLost on the UI thread.
	a.workbenchDragFocusLost()
	if a.fileDragActive() || a.seamPayloadActive() {
		t.Fatalf("focus loss kept the file drag in flight: active=%v payload=%v", a.fileDragActive(), a.seamPayloadActive())
	}
}

func TestConversationSplitDragAndReference(t *testing.T) {
	for _, mode := range []string{"dark", "light"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			first, second := a.state.Sessions[0], a.state.Sessions[1]
			sendDesktopMessage(t, a, first.ID, "Compare the release notes")
			sendDesktopMessage(t, a, second.ID, "Check the disk usage")
			a.selectSession(first.ID)
			settings := a.state.Settings
			settings.Appearance.Mode = mode
			settings.Appearance.ThemeID = "gcode-" + mode
			desktopExecute(t, a.service, contracts.UpdateSettings{Settings: &settings})
			a.apply(desktopSnapshot(t, a.service, first.ID))
			tt := ui.NewTester(a.View, 1600, 880)
			t.Cleanup(tt.Close)
			tt.Frame()
			if err := tt.Focus("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Type("Keep this draft")
			area := conversationAreaBox(t, tt)
			tcPaneDrag(tt, sidebarGrip(t, tt, second.Title), ui.Point{X: area.X + area.W/5, Y: area.Center().Y})
			tt.Advance(time.Second)
			if len(worklayout.Leaves(a.panes.tree)) != 2 || a.sessionID != second.ID {
				t.Fatal("edge drop did not open second conversation")
			}
			target := a.paneComposerBounds(a.panes.active).Center()
			tcPaneDrag(tt, paneGrip(t, tt, first.Title), target)
			tt.Advance(time.Second)
			captureTitlebarImage(t, "split-"+mode, tt)
			for _, body := range []string{"Compare the release notes", "Check the disk usage"} {
				if !tt.HasText(body) {
					t.Errorf("missing user message %q", body)
				}
			}
			ref := contracts.PromptReference{Kind: "session", ID: first.ID, Label: first.Title}
			if !promptHasReference(a.draft, ref) || promptCanonical(a.prompt.doc.Text()) != a.draft || a.sessionDraft(first.ID) != "Keep this draft" {
				t.Errorf("composer drop: draft=%q, other=%q", a.draft, a.sessionDraft(first.ID))
			}
			draft, ok := tt.Find("Message to " + first.Title)
			if !ok {
				t.Fatal("parked draft missing")
			}
			tcPaneDrag(tt, paneGrip(t, tt, second.Title), draft.Center())
			other := contracts.PromptReference{Kind: "session", ID: second.ID, Label: second.Title}
			if got := a.sessionDraft(first.ID); got != "Keep this draft "+other.Markdown() || a.sessionID != second.ID {
				t.Fatalf("drop on other input changed selection or draft: %q", got)
			}
			tt.Advance(time.Second)
			captureTitlebarImage(t, "split-both-"+mode, tt)
			if err := tt.Click("Message to " + first.Title); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Type("more")
			if a.sessionID != first.ID || !strings.Contains(a.draft, "more") || !promptHasReference(a.draft, other) || a.sessionDraft(second.ID) != ref.Markdown() {
				t.Fatalf("typing after activation: selected=%q draft=%q other=%q", a.sessionID, a.draft, a.sessionDraft(second.ID))
			}
			tt.Resize(760, 700)
			tt.Frame()
			if _, ok := tt.Find("Open conversation " + second.Title); ok {
				t.Fatal("sibling still mounted when narrow")
			}
			tt.Resize(1600, 880)
			tt.Frame()
			if _, ok := tt.Find("Open conversation " + second.Title); !ok || !strings.Contains(a.draft, "more") || !promptHasReference(a.draft, other) {
				t.Fatal("widening lost sibling or current draft")
			}
		})
	}
}

func TestSidebarRowCenterReference(t *testing.T) {
	a := testApp(t)
	first, second := a.state.Sessions[0], a.state.Sessions[1]
	a.selectSession(first.ID)
	tt := ui.NewTester(a.View, 1600, 880)
	t.Cleanup(tt.Close)
	tt.Frame()
	row, ok := tt.Find(second.Title)
	if !ok {
		t.Fatal("row missing")
	}
	area := conversationAreaBox(t, tt)
	from := row.Center()
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 12, Y: from.Y})
	tt.Frame()
	tt.MoveTo(ui.Point{X: area.X + area.W/6, Y: area.Center().Y})
	tt.Advance(paneDropDelay + time.Millisecond)
	if drop := a.paneDrop(); !drop.Visible || drop.Disabled || drop.Intent.Kind != worklayout.IntentSplit {
		t.Fatalf("row edge preview=%+v", drop)
	}
	captureTitlebarImage(t, "row-edge", tt)
	tt.Key(0, ui.KeyEscape)
	tt.Release(area.Center())
	tt.Frame()
	if a.paneDrop().Active || a.sidebarUI.conversationDrag().Peek() != "" || a.draft != "" || len(worklayout.Leaves(a.panes.tree)) != 1 {
		t.Fatal("cancelled row drag changed draft, layout, or left a preview")
	}
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 12, Y: from.Y})
	tt.Frame()
	tt.MoveTo(area.Center())
	tt.Advance(paneDropDelay + time.Millisecond)
	captureTitlebarImage(t, "row-center", tt)
	if drop := a.paneDrop(); !drop.Visible || drop.Disabled || drop.Intent.Kind != worklayout.IntentReference {
		t.Fatalf("row center preview=%+v", drop)
	}
	tt.Release(area.Center())
	tt.Frame()
	if a.paneDrop().Active || a.sidebarUI.conversationDrag().Peek() != "" {
		t.Fatal("row preview stayed after release")
	}
	if a.sessionID != first.ID || !promptHasReference(a.draft, contracts.PromptReference{Kind: "session", ID: second.ID}) {
		t.Fatalf("row drop selected source=%t draft=%q", a.sessionID == second.ID, a.draft)
	}
	a.openSessionBeside(second.ID)
	tt.Frame()
	count := 0
	for _, text := range tt.Texts() {
		if text == "No messages yet" {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("expected both empty conversations to show an empty state, got %d", count)
	}
	input, ok := tt.Find("Message to " + first.Title)
	if !ok {
		t.Fatal("missing other input")
	}
	row, ok = tt.Find(second.Title)
	if !ok {
		t.Fatal("missing source row")
	}
	tcPaneDrag(tt, row.Center(), input.Center())
	if len(worklayout.Leaves(a.panes.tree)) != 2 || a.sessionID != second.ID || a.sessionDraft(first.ID) != (contracts.PromptReference{Kind: "session", ID: second.ID, Label: second.Title}).Markdown() {
		t.Fatal("row drop on inactive composer duplicated a reference or split the pane")
	}
}

func TestNewConversationIgnoresSplitEdgesAndAcceptsCenterReference(t *testing.T) {
	a := testApp(t)
	first, second := a.state.Sessions[0], a.state.Sessions[1]
	a.selectSession(first.ID)
	tt := ui.NewTester(a.View, 1600, 880)
	t.Cleanup(tt.Close)
	tt.Frame()
	a.newConversation()
	tt.Frame()
	row, ok := tt.Find(second.Title)
	if !ok {
		t.Fatal("sidebar row missing")
	}
	tt.MoveTo(row.Center())
	tt.Frame()
	if _, ok := tt.Find(sidebarGripName(second.Title)); ok {
		t.Fatal("split grip on new conversation")
	}
	area := conversationAreaBox(t, tt)
	for _, target := range []ui.Point{
		{X: area.X + 30, Y: area.Center().Y}, {X: area.X + area.W - 30, Y: area.Center().Y},
		{X: area.Center().X, Y: area.Y + 55}, {X: area.Center().X, Y: area.Y + area.H - 30},
	} {
		tt.Press(row.Center(), 0)
		tt.MoveTo(ui.Point{X: row.Center().X + 12, Y: row.Center().Y})
		tt.Frame()
		tt.MoveTo(target)
		tt.Advance(paneDropDelay + time.Millisecond)
		if a.paneDrop().Visible {
			t.Fatalf("unexpected preview at %v", target)
		}
		tt.Release(target)
		tt.Frame()
		if a.draft != "" || a.sessionID != "" || len(worklayout.Leaves(a.panes.tree)) != 1 {
			t.Fatalf("edge changed layout or draft at %v", target)
		}
	}
	tcPaneDrag(tt, row.Center(), area.Center())
	if !promptHasReference(a.draft, contracts.PromptReference{Kind: "session", ID: second.ID}) || a.sessionID != "" {
		t.Fatalf("center dropped into wrong draft: %q", a.draft)
	}
}

// promptHasReference reports a draft that already carries the reference: one
// chip per reference, however it arrived.
func promptHasReference(draft string, ref contracts.PromptReference) bool {
	for _, part := range contracts.ParsePrompt(draft) {
		if part.Reference != nil && part.Reference.Kind == ref.Kind && part.Reference.ID == ref.ID {
			return true
		}
	}
	return false
}
