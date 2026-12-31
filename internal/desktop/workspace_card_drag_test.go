package desktop

import (
	"math"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

func TestCardReorderFollowsPointerAndCommitsOnce(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			settings := a.state.Settings
			settings.Appearance.ThemeID = "gcode-" + mode
			settings.Appearance.Mode = mode
			settings.Appearance.ReduceMotion = false
			settings.Appearance.MotionPreference = "full"
			desktopExecute(t, a.service, contracts.UpdateSettings{Settings: &settings})
			a.apply(desktopSnapshot(t, a.service))
			a.captionButtons = true
			a, tt, leaves := splitApp(t, a)
			defer tt.Close()
			first, second := leaves[0].ID, leaves[1].ID
			for _, l := range leaves {
				sendDesktopMessage(t, a, a.paneSession(l.ID), "Review "+a.sessionOfLeaf(l.ID).Title)
			}
			a.apply(desktopSnapshot(t, a.service, a.paneSession(first), a.paneSession(second)))
			tt.Advance(time.Second)
			if err := tt.Click("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Type("Keep this draft")
			tt.Frame()
			title := func(id worklayout.PaneID) ui.Rect {
				r, ok := tt.Find("Open conversation " + a.sessionOfLeaf(id).Title)
				if !ok {
					t.Fatalf("missing title %s", id)
				}
				return r
			}
			before, other := title(first), title(second)
			start := ui.Point{X: before.X + 70, Y: before.Center().Y}
			end := ui.Point{X: other.X + 90, Y: start.Y + 4}
			region := a.paneRegion()
			old, undo, active := region.tree, len(a.paneUndo), region.active
			captureWorkbenchAudit(t, tt, "drag-start-"+mode)
			tt.Press(start, 0)
			tt.MoveTo(end)
			tt.Frame()
			drop := a.paneDrop()
			if !drop.Header || !drop.Visible || drop.Disabled || drop.Intent.Kind != worklayout.IntentReorder {
				t.Fatalf("drop=%+v", drop)
			}
			if moved := title(first); math.Abs(float64(moved.X-before.X-end.X+start.X)) > 1 || math.Abs(float64(moved.Y-before.Y-end.Y+start.Y)) > 1 {
				t.Fatalf("pointer %v -> %v, title %v -> %v", start, end, before, moved)
			}
			tt.Advance(24 * time.Millisecond)
			mid := title(second)
			if !(mid.X > float32(paneLeafBox(a, first).X)+8 && mid.X < other.X) {
				t.Fatalf("missing intermediate frame: %v -> %v -> %v", other, mid, before)
			}
			captureWorkbenchAudit(t, tt, "drag-moving-"+mode)
			// Reverse before the first animation settles. No jump back to either endpoint.
			tt.MoveTo(ui.Point{X: start.X + 25, Y: start.Y + 10})
			if back := title(second); back.X < mid.X-1 || back.X >= other.X {
				t.Fatalf("reversal jumped from %v to %v", mid, back)
			}
			tt.MoveTo(end)
			tt.Advance(time.Second)
			if region.tree != old || len(a.paneUndo) != undo || a.draft != "Keep this draft" {
				t.Fatal("preview changed durable state")
			}
			settled := title(second)
			if math.Abs(float64(settled.X-before.X)) > 1 {
				t.Fatalf("neighbour missed slot %v", settled)
			}
			stats := tt.Stats()
			for range 20 {
				end.X += 2
				tt.MoveTo(end)
			}
			after := tt.Stats()
			if after.Made != stats.Made || after.Measured != stats.Measured || after.Shaped != stats.Shaped {
				t.Errorf("pointer movement rebuilt or reshaped the conversation")
			}
			t.Logf("20 moves: frames=%d made=%d measured=%d shaped=%d repainted layers=%d", after.Frames-stats.Frames, after.Made-stats.Made, after.Measured-stats.Measured, after.Shaped-stats.Shaped, after.Layers-stats.Layers)
			captureWorkbenchAudit(t, tt, "drag-held-"+mode)
			tt.Release(end)
			if region.tree == old || worklayout.Leaves(region.tree)[1].ID != first || len(a.paneUndo) != undo+1 || region.active != active {
				t.Fatalf("wrong commit: %+v, undo %d, active %s", worklayout.Leaves(region.tree), len(a.paneUndo), region.active)
			}
			if a.cardGesture.Peek() == nil {
				t.Fatal("no settling animation")
			}
			tt.Advance(time.Second)
			tt.Frame()
			if a.cardGesture.Peek() != nil || a.paneDrop().Active || a.draft != "Keep this draft" || !tt.Focused("Message") {
				t.Fatalf("settling left motion=%v, drop=%v, draft=%q, focus=%t", a.cardGesture.Peek() != nil, a.paneDrop(), a.draft, tt.Focused("Message"))
			}
			captureWorkbenchAudit(t, tt, "drag-done-"+mode)
			if !a.undoPaneLayout(nil) || worklayout.Leaves(a.paneRegion().tree)[0].ID != first {
				t.Fatal("undo must restore the original order")
			}
		})
	}
}

func TestCardReorderKeepsEachConversationAtItsReadingPosition(t *testing.T) {
	a, tt, leaves := splitApp(t, historyApp(t))
	defer tt.Close()
	reading, following := leaves[0].ID, leaves[1].ID
	top := scrollLeafToStart(t, a, tt, reading)
	tail := a.paneScroll(following)
	tt.Advance(time.Second)
	before, latest := top.viewport(), tail.viewport()
	if before.atEnd || !latest.atEnd {
		t.Fatalf("expected independent reading positions: %+v, %+v", before, latest)
	}
	from := paneGrip(t, tt, a.sessionOfLeaf(reading).Title)
	to := paneGrip(t, tt, a.sessionOfLeaf(following).Title)
	tt.Press(from, 0)
	tt.MoveTo(to)
	tt.Advance(time.Second)
	tt.Release(to)
	tt.Advance(time.Second)
	tt.Frame()
	before.bounds.X, latest.bounds.X = latest.bounds.X, before.bounds.X
	if got := a.paneScroll(reading); got != top || got.viewport() != before {
		t.Fatalf("reading position after reorder: got %+v, want %+v", got.viewport(), before)
	}
	if got := a.paneScroll(following); got != tail || got.viewport() != latest {
		t.Fatalf("following position after reorder: got %+v, want %+v", got.viewport(), latest)
	}
	tt.Scroll(before.bounds.Center(), 0, 4000)
	tt.Advance(time.Second)
	if !top.viewport().atEnd || tail.viewport() != latest {
		t.Fatalf("wheel reached wrong card: %+v, %+v", top.viewport(), tail.viewport())
	}
}

func TestCardHeaderSwitchesAtHalfTravelInBothDirections(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	defer tt.Close()
	for i, leaf := range leaves {
		from, to := leaf.ID, leaves[1-i].ID
		start := paneGrip(t, tt, a.sessionOfLeaf(from).Title)
		travel := float32(paneLeafBox(a, to).X - paneLeafBox(a, from).X)
		tt.Press(start, 0)
		for _, fraction := range []float32{.48, .52, .48, .52} {
			point := ui.Point{X: start.X + travel*fraction, Y: start.Y}
			tt.MoveTo(point)
			want := worklayout.PaneID("")
			if fraction > .5 {
				want = to
			}
			if got := a.paneDrop().Target; got != want {
				t.Fatalf("drag from %s at %.2f: target %q, want %q", from, fraction, got, want)
			}
		}
		tt.Key(0, ui.KeyEscape)
		tt.Release(start)
		tt.Advance(time.Second)
	}
}

func TestCardUnequalSlotPreviewMatchesLanding(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.MotionPreference = "full"
	a.state.Settings.Appearance.ReduceMotion = false
	a.saveSettings()
	a, tt, leaves := splitApp(t, a)
	defer tt.Close()
	first, second := leaves[0].ID, leaves[1].ID
	seam, ok := tt.Find("Conversation divider")
	if !ok {
		t.Fatal("missing split handle")
	}
	from := seam.Center()
	tt.Drag(from, ui.Point{X: from.X - 350, Y: from.Y})
	tt.Advance(time.Second)
	small, large := paneLeafBox(a, first), paneLeafBox(a, second)
	if small.W >= large.W-500 {
		t.Fatalf("could not create unequal slots %v, %v", small, large)
	}
	start := paneGrip(t, tt, a.sessionOfLeaf(first).Title)
	end := paneGrip(t, tt, a.sessionOfLeaf(second).Title)
	tt.Press(start, 0)
	tt.MoveTo(end)
	tt.Advance(time.Second)
	preview := a.paneDrop()
	if preview.Disabled || preview.Intent.Kind != worklayout.IntentReorder || preview.Layout == nil {
		t.Fatalf("bad preview: %+v", preview)
	}
	input := func() ui.Rect {
		t.Helper()
		r, ok := tt.Find("Message")
		if !ok || !insideLeaf(r, small) {
			t.Fatalf("editor %v outside destination %v", r, small)
		}
		return r
	}
	captureWorkbenchAudit(t, tt, "unequal-held")
	before := input()
	tt.Release(end)
	tt.Advance(time.Second)
	captureWorkbenchAudit(t, tt, "unequal-landed")
	if after := input(); before != after || a.paneRegion().tree != preview.Layout || paneLeafBox(a, first) != large || paneLeafBox(a, second) != small {
		t.Errorf("layout changed after preview: editor %v -> %v", before, after)
	}
}

func TestCardDragThroughMetadataRefreshAndResize(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	defer tt.Close()
	source, target := leaves[0].ID, leaves[1].ID
	session := a.sessionOfLeaf(source)
	old := a.paneRegion().tree
	from, to := paneGrip(t, tt, session.Title), dropPreviewLeafBox(a, target).Center()
	tt.Press(from, 0)
	tt.MoveTo(to)
	editSessions(t, a, func(sessions []contracts.Session) []contracts.Session {
		for i := range sessions {
			if sessions[i].ID == session.ID {
				sessions[i].Title = "A newly generated title"
			}
		}
		return sessions
	})
	tt.Frame()
	if !a.paneDrop().Header {
		t.Fatal("title update interrupted the gesture")
	}
	tt.Release(to)
	tt.Advance(time.Second)
	if worklayout.Leaves(a.paneRegion().tree)[1].ID != source || a.paneRegion().tree == old {
		t.Fatal("renamed card failed to move")
	}
	from = paneGrip(t, tt, "A newly generated title")
	to = dropPreviewLeafBox(a, target).Center()
	tt.Press(from, 0)
	tt.MoveTo(to)
	tt.Resize(640, 700)
	tt.Frame()
	tt.Release(to)
	tt.Resize(1600, 880)
	tt.Advance(time.Second)
	if a.cardGesture.Peek() != nil || a.paneDrop().Active || worklayout.Leaves(a.paneRegion().tree)[1].ID != source {
		t.Fatal("window resize committed an old preview or left the drag in progress")
	}
}

func TestCardReorderAcrossRowsAndRegrab(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.MotionPreference = "full"
	a.state.Settings.Appearance.ReduceMotion = false
	a.saveSettings()
	a.sidebar = true
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1900, 1120)
	defer tt.Close()
	tt.Frame()
	tree := conversationCross()
	sessions := leafSessions(t, a, tree)
	installConversationTree(t, a, tt, tree, sessions, "conversation-1")
	tt.Advance(time.Second)
	source := worklayout.PaneID("conversation-1")
	start := paneGrip(t, tt, a.sessionOfLeaf(source).Title)
	dest := dropPreviewLeafBox(a, "conversation-4").Center()
	undo := len(a.paneUndo)
	tt.Press(start, 0)
	tt.MoveTo(dest)
	tt.Advance(80 * time.Millisecond)
	captureWorkbenchAudit(t, tt, "cross-row-moving")
	tt.Release(dest)
	tt.Frame()
	tt.Advance(32 * time.Millisecond)
	if a.cardGesture.Peek() == nil || len(a.paneUndo) != undo+1 {
		t.Fatal("no landing to interrupt")
	}
	order := worklayout.Leaves(a.paneRegion().tree)
	for i, want := range []worklayout.PaneID{"conversation-2", "conversation-3", "conversation-4", "conversation-1"} {
		if order[i].ID != want || a.paneSession(want) != sessions[want] {
			t.Fatalf("wrong position: %v", order)
		}
	}
	grip := paneGrip(t, tt, a.sessionOfLeaf(source).Title)
	tt.Press(grip, 0)
	tt.MoveTo(ui.Point{X: grip.X - 12, Y: grip.Y})
	tt.Frame()
	again := paneGrip(t, tt, a.sessionOfLeaf(source).Title)
	if math.Abs(float64(again.X-grip.X+12)) > 1 || math.Abs(float64(again.Y-grip.Y)) > 1 {
		t.Fatalf("second drag jumped: %v -> %v", grip, again)
	}
	tt.MoveTo(start)
	tt.Release(start)
	tt.Advance(time.Second)
	captureWorkbenchAudit(t, tt, "cross-row-done")
	if got := worklayout.Leaves(a.paneRegion().tree); got[0].ID != source || len(a.paneUndo) != undo+2 || a.cardGesture.Peek() != nil {
		t.Fatalf("second drag did not land: %v", got)
	}
}

func TestCardDragEdgeReflowsAndReducedMotion(t *testing.T) {
	for _, motion := range []string{"full", "reduced"} {
		t.Run(motion, func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.MotionPreference = motion
			a.state.Settings.Appearance.ReduceMotion = false
			a.saveSettings()
			a, tt, leaves := splitApp(t, a)
			defer tt.Close()
			source, target := leaves[0].ID, leaves[1].ID
			start := paneGrip(t, tt, a.sessionOfLeaf(source).Title)
			other := dropPreviewLeafBox(a, target)
			unchanged := ui.Point{X: other.X + 6, Y: other.Center().Y}
			tree, undo := a.paneRegion().tree, len(a.paneUndo)
			tcPaneDrag(tt, start, unchanged)
			tt.Advance(time.Second)
			if a.paneRegion().tree != tree || len(a.paneUndo) != undo {
				t.Fatal("drop along the current side changed the layout")
			}
			end := ui.Point{X: other.Center().X, Y: other.Y + 12}
			tt.Press(start, 0)
			tt.MoveTo(end)
			tt.Frame()
			if drop := a.paneDrop(); drop.Intent.Kind != worklayout.IntentMove || drop.Disabled || drop.Zone != worklayout.ZoneTop {
				t.Fatalf("expected a top split: %+v", drop)
			}
			tt.Release(end)
			if (motion == "reduced") != (a.cardGesture.Peek() == nil) {
				t.Fatalf("landing ignored %s motion setting", motion)
			}
			tt.Advance(time.Second)
			top, bottom := dropPreviewLeafBox(a, source), dropPreviewLeafBox(a, target)
			if top.X != bottom.X || top.W != bottom.W || top.Y+top.H >= bottom.Y-a.shellBand || a.cardGesture.Peek() != nil || len(a.paneUndo) != undo+1 {
				t.Fatalf("bad final layout: %v, %v", top, bottom)
			}
			if _, ok := tt.Find("Conversation divider"); !ok {
				t.Fatal("edge move lost the resize handle")
			}
			if !a.undoPaneLayout(nil) {
				t.Fatal("cannot undo the edge move")
			}
			tt.Frame()
			if got := dropPreviewLeafBox(a, target); got != other {
				t.Fatalf("undo: %v -> %v", other, got)
			}
		})
	}
}

func TestCardDragCancelAndComposer(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	defer tt.Close()
	first, second := leaves[0].ID, leaves[1].ID
	title := a.sessionOfLeaf(first).Title
	old, undo := a.paneRegion().tree, len(a.paneUndo)
	for _, cancel := range []string{"escape", "outside", "blur"} {
		start := paneGrip(t, tt, title)
		end := dropPreviewLeafBox(a, second).Center()
		tt.Press(start, 0)
		tt.MoveTo(end)
		tt.Frame()
		if drop := a.paneDrop(); drop.Intent.Kind != worklayout.IntentReorder || drop.Disabled {
			t.Fatalf("%s: %v", cancel, drop)
		}
		switch cancel {
		case "escape":
			tt.Key(0, ui.KeyEscape)
		case "outside":
			end = ui.Point{X: 0, Y: 0}
			tt.MoveTo(end)
		case "blur":
			a.workbenchDragFocusLost()
		}
		tt.Release(end)
		tt.Advance(time.Second)
		if tt.Focused("Rename session") {
			t.Fatal("cancelled drag opened rename")
		}
		if a.paneRegion().tree != old || len(a.paneUndo) != undo || a.paneDrop().Active || a.cardGestureSignal().Peek() != nil || a.draft != "" {
			t.Fatalf("%s did not cancel: %v, draft=%q", cancel, a.paneDrop(), a.draft)
		}
	}
	input := a.paneComposerBounds(second)
	if input.W == 0 {
		t.Fatal("missing composer")
	}
	own := a.paneComposerBounds(first).Center()
	at := input.Center()
	at.Y = input.Y - 5
	tt.Press(paneGrip(t, tt, title), 0)
	tt.MoveTo(at)
	tt.Frame()
	if !tt.HasText("Drop to reference this conversation") {
		t.Fatalf("missing reference hint: %v", tt.Texts())
	}
	captureTitlebarImage(t, "drop-hint", tt)
	tt.Release(at)
	tt.Advance(time.Second)
	tt.Press(paneGrip(t, tt, title), 0)
	tt.MoveTo(input.Center())
	tt.Frame()
	if !tt.HasText("This reference is already in the draft") {
		t.Fatalf("missing duplicate hint: %v", tt.Texts())
	}
	tt.MoveTo(own)
	tt.Frame()
	if !tt.HasText("Cannot reference this conversation from itself") {
		t.Fatalf("missing self-reference hint: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(at)
	tt.Advance(time.Second)
	if !promptHasReference(a.draft, contracts.PromptReference{Kind: "session", ID: a.paneSession(first)}) || a.paneRegion().tree != old {
		t.Fatalf("composer drop %q tree=%v", a.draft, a.paneRegion().tree)
	}
}
