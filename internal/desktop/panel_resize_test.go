package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/design"
)

func TestResizeBounceOffsetPulsesAtTheEdge(t *testing.T) {
	if got := resizeBounceOffset(resizeEdgeMax, 0); got != 0 {
		t.Fatalf("the bounce starts at rest, got %g", got)
	}
	peak := resizeBounceOffset(resizeEdgeMax, resizeBounceOutShare)
	if peak < resizeBounceTravel-0.01 || peak > resizeBounceTravel+0.01 {
		t.Fatalf("the bounce should reach its travel, got %g", peak)
	}
	if got := resizeBounceOffset(resizeEdgeMax, 1); got != 0 {
		t.Fatalf("the bounce comes home, got %g", got)
	}
	if got := resizeBounceOffset(resizeEdgeMin, resizeBounceOutShare); got > -resizeBounceTravel+0.01 {
		t.Fatalf("the minimum edge bounces the other way, got %g", got)
	}
}

func TestSplitResizeKeepsTheWidthInsideItsLimits(t *testing.T) {
	var resize splitResize
	request := float32(500)
	var width, painted float32
	var ctx *ui.Context
	sample := func() { width = resize.observe(request, design.SidebarMin, design.SidebarMax, false) }
	paint := func() { painted = resize.paint(width, false) }
	tt := ui.NewTester(func() {
		ctx = ui.Current()
	}, 400, 300)
	ctx.Post(sample)
	tt.Frame()
	if width != design.SidebarMax {
		t.Fatalf("a push past the maximum keeps the width at its limit, got %g", width)
	}
	if resize.held != resizeEdgeMax || resize.bounced != resizeEdgeMax || resize.started.IsZero() {
		t.Fatalf("the limit the pointer crossed should be latched, got %v", resize.held)
	}
	started := resize.started
	request = 520
	ctx.Post(sample)
	tt.Frame()
	if !resize.started.Equal(started) {
		t.Fatal("a held edge restarted the bounce")
	}
	// Back inside: the seam takes the pointer's width at once, and the pulse
	// already running plays out rather than snapping by its remaining travel.
	request = 300
	ctx.Post(sample)
	tt.Frame()
	if resize.held != resizeEdgeNone {
		t.Fatalf("the held edge should clear, got %v", resize.held)
	}
	if width != 300 {
		t.Fatalf("the width inside the limits is the one the pointer asked for, got %g", width)
	}
	// The pulse started at zero travel; it still owes its travel a moment on.
	tt.Advance(resizeBounceDuration / 3)
	ctx.Post(paint)
	tt.Frame()
	if painted <= 300 || resize.started.IsZero() {
		t.Fatalf("the running pulse should still show, painted %g", painted)
	}
	tt.Advance(resizeBounceDuration)
	request = 310
	ctx.Post(func() { sample(); paint() })
	tt.Frame()
	if painted != 310 {
		t.Fatalf("the pulse should have finished, painted %g", painted)
	}
}

func TestSidebarDragSavesOnceTheDragRests(t *testing.T) {
	a := testApp(t)
	holdDesktopJobs(t, a)
	tt := ui.NewTester(a.View, 1320, 880)
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar divider missing")
	}
	handle := divider.Center()
	tt.Press(handle, 0)
	tt.MoveTo(ui.Point{X: handle.X + 30, Y: handle.Y})
	tt.MoveTo(ui.Point{X: handle.X + 50, Y: handle.Y})
	tt.MoveTo(ui.Point{X: handle.X + 70, Y: handle.Y})
	tt.Release(ui.Point{X: handle.X + 70, Y: handle.Y})
	width := a.sidebarWidth
	if width < 316 || width > 336 {
		t.Fatalf("sidebar drag did not move the width: %g", width)
	}
	if len(queuedOperations[contracts.UpdateSettings](a)) != 0 {
		t.Fatalf("the drag saved on its way: %d settings writes", len(queuedOperations[contracts.UpdateSettings](a)))
	}
	tt.Advance(paneWidthSaveDelay)
	if len(queuedOperations[contracts.UpdateSettings](a)) != 1 {
		t.Fatalf("the resting drag should save once, got %d", len(queuedOperations[contracts.UpdateSettings](a)))
	}
	if queuedOperations[contracts.UpdateSettings](a)[0].Settings.SidebarWidth != float64(width) {
		t.Fatalf("the resting width did not reach the store: %g", queuedOperations[contracts.UpdateSettings](a)[0].Settings.SidebarWidth)
	}
}

// Reaching the minimum keeps the pane open. Continuing the same drag closes
// only that pane, and reopening restores its minimum width.
func TestPanelDragPastMinimumCloses(t *testing.T) {
	for _, panel := range []struct {
		name, label string
		index       int
		minimum     float32
	}{
		{"sidebar", "Session sidebar", 0, design.SidebarMin},
		{"workspace", "Tools workspace", 1, design.RightMin},
		{"files", "Files explorer", 2, design.FilesMin},
	} {
		for _, reduced := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/reduced=%t", panel.name, reduced), func(t *testing.T) {
				a := testApp(t)
				holdDesktopJobs(t, a)
				a.selectSession(a.state.Sessions[0].ID)
				a.state.Settings.Appearance.ReduceMotion = reduced
				a.workspace.OpenSurface("changes")
				a.sidebar, a.right, a.files = true, true, true
				tt := ui.NewTester(a.View, 1800, 880)
				pane, ok := tt.Find(panel.label)
				if !ok {
					t.Fatal("pane missing")
				}
				width := func() float32 {
					return [3]float32{a.sidebarWidth, a.rightWidth, a.filesWidth}[panel.index]
				}
				open := func() [3]bool { return [3]bool{a.sidebar, a.right, a.files} }
				seam, direction := pane.X-1, float32(1)
				if panel.index == 0 {
					seam, direction = pane.X+pane.W, -1
				}
				// The handle sits in the middle of the seam; its edge
				// segments never respond, so the drag starts there.
				target := seam + direction*(width()-panel.minimum)
				tt.Press(ui.Point{X: seam, Y: 440}, 0)
				tt.MoveTo(ui.Point{X: target, Y: 440})
				if !open()[panel.index] || width() != panel.minimum {
					t.Fatalf("at minimum: open=%v width=%g, want open at %g", open(), width(), panel.minimum)
				}
				tt.MoveTo(ui.Point{X: target + direction*12, Y: 440})
				if open()[panel.index] {
					t.Fatal("continuing past the minimum did not close the pane before release")
				}
				for i, otherOpen := range open() {
					if i != panel.index && !otherOpen {
						t.Fatalf("drag closed neighboring pane %d", i)
					}
				}
				tt.Release(ui.Point{X: target + direction*12, Y: 440})
				tt.Advance(300 * time.Millisecond)
				if _, visible := tt.Find(panel.label); visible || a.panelPainted[panel.index] != 0 {
					t.Fatal("closed pane remained visible")
				}
				a.setPanel(panel.index, true)
				tt.Frame()
				tt.Advance(300 * time.Millisecond)
				if _, visible := tt.Find(panel.label); !visible || width() != panel.minimum {
					t.Fatalf("reopened pane: visible=%t width=%g, want %g", visible, width(), panel.minimum)
				}
				if len(queuedOperations[contracts.UpdateSettings](a)) == 0 {
					t.Fatal("dragged width was not saved")
				}
				saved := queuedOperations[contracts.UpdateSettings](a)[len(queuedOperations[contracts.UpdateSettings](a))-1].Settings
				if got := [3]float64{saved.SidebarWidth, saved.RightPaneWidth, saved.FilesWidth}[panel.index]; got != float64(panel.minimum) {
					t.Fatalf("saved width=%g, want %g", got, panel.minimum)
				}
				pane, _ = tt.Find(panel.label)
				seam = pane.X - 1
				if panel.index == 0 {
					seam = pane.X + pane.W
				}
				tt.Press(ui.Point{X: seam, Y: 440}, 0)
				tt.MoveTo(ui.Point{X: seam + direction*80, Y: 440})
				tt.Release(ui.Point{X: seam + direction*80, Y: 440})
				if open()[panel.index] {
					t.Fatal("a fast drag after reopening did not close the pane")
				}
			})
		}
	}
}

// An arrow step on the focused divider lands after the frame that built the
// split; the next frame adopts and keeps it.
func TestPanelDragWhileNeighborIsOpening(t *testing.T) {
	for _, test := range []struct {
		name           string
		index, opening int
		label          string
		min            float32
	}{
		{"sidebar", 0, 2, "Session sidebar", design.SidebarMin},
		{"workspace", 1, 0, "Tools workspace", design.RightMin},
		{"files", 2, 0, "Files explorer", design.FilesMin},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t)
			holdDesktopJobs(t, a)
			a.selectSession(a.state.Sessions[0].ID)
			a.state.Settings.Appearance.MotionPreference = "full"
			a.workspace.OpenSurface("changes")
			a.sidebar, a.right, a.files = test.opening != 0, true, test.opening != 2
			tt := ui.NewTester(a.View, 1800, 880)
			defer tt.Close()
			tt.Frame()
			a.setPanel(test.opening, true)
			tt.Frame()
			tt.Advance(90 * time.Millisecond)
			pane, ok := tt.Find(test.label)
			if !ok || !a.panelAnimating(test.opening) {
				t.Fatalf("missing animated neighbor for %s", test.name)
			}
			x, direction := pane.X, float32(1)
			if test.index == 1 {
				x -= design.WorkspaceGap / 2
			}
			if test.index == 0 {
				x, direction = pane.X+pane.W, -1
			}
			width := func() float32 { return [3]float32{a.sidebarWidth, a.rightWidth, a.filesWidth}[test.index] }
			open := func() bool { return [3]bool{a.sidebar, a.right, a.files}[test.index] }
			target := x + direction*(width()-test.min)
			tt.Press(ui.Point{X: x, Y: 440}, 0)
			tt.MoveTo(ui.Point{X: target, Y: 440})
			if !open() || width() != test.min {
				t.Fatalf("resizing at the minimum with another pane moving: open=%v width=%v", open(), width())
			}
			tt.Advance(2 * panelTweenFrame)
			beyond := ui.Point{X: target + direction*12, Y: 440}
			tt.MoveTo(beyond)
			if open() {
				t.Fatal("animation dropped the active drag before crossing the minimum")
			}
			tt.Release(beyond)
			tt.Advance(300 * time.Millisecond)
			if a.seamDrag.active || a.dragOrigin.known || a.paneSeam.active || a.panelAnimating(test.opening) {
				t.Fatalf("unfinished resize after collapse: drag=%+v origin=%+v", a.seamDrag, a.dragOrigin)
			}
		})
	}
}

func TestDragTakesOverOpeningPanel(t *testing.T) {
	for _, panel := range []struct {
		name, seam, content string
		index               int
		targetX             float32
	}{
		{"sidebar", string(columnChat), "Session sidebar", 0, 322},
		{"workspace", string(columnRight), "Workspace surface", 1, 990},
		{"files", string(columnFiles), "Files explorer", 2, 1246},
	} {
		t.Run(panel.name, func(t *testing.T) {
			a := testApp(t)
			holdDesktopJobs(t, a)
			a.selectSession(a.state.Sessions[0].ID)
			a.state.Settings.Appearance.MotionPreference = "full"
			a.workspace.OpenSurface("changes")
			a.sidebar, a.right, a.files = false, false, false
			tt := ui.NewTester(a.View, 1600, 880)
			defer tt.Close()
			a.setPanel(panel.index, true)
			tt.Frame()
			tt.Advance(90 * time.Millisecond)
			handle, ok := paneSeamHandleAt(a, panel.seam)
			if !ok || !a.panelAnimating(panel.index) {
				t.Fatal("missing opening pane")
			}
			start := handle.Center()
			target := ui.Point{X: panel.targetX, Y: start.Y}
			tt.Press(start, 0)
			tt.MoveTo(target)
			check := func(phase string) {
				t.Helper()
				got, ok := tt.Find(panel.content)
				left, right := target.X+design.WorkspaceGap/2, 1600-design.WorkspaceInset
				if panel.index == 0 {
					left, right = 0, target.X
				}
				if !ok || got.X != left || got.X+got.W != right {
					t.Errorf("%s: content %+v, want edges %g..%g", phase, got, left, right)
				}
			}
			check("held")
			tt.Release(target)
			check("released")
			tt.Advance(300 * time.Millisecond)
			check("settled")
		})
	}
}

func TestPanelMinimumWithFractionalNeighborWidths(t *testing.T) {
	a := testApp(t)
	holdDesktopJobs(t, a)
	a.selectSession(a.state.Sessions[0].ID)
	a.sidebar, a.right, a.files = true, true, true
	tt := ui.NewTester(a.View, 1800, 880)
	defer tt.Close()
	tt.Frame()
	a.frameColumns = paintPanels(a.shellWidth, [3]float32{256, 132.434, 100.1}, a.fit)
	a.markShellLayout()
	tt.Frame()
	tt.Press(ui.Point{X: 256, Y: 440}, 0)
	minimum := ui.Point{X: design.SidebarMin, Y: 440}
	tt.MoveTo(minimum)
	if !a.sidebar || a.sidebarWidth != design.SidebarMin {
		t.Fatalf("at the minimum: open=%t width=%g start=%g", a.sidebar, a.sidebarWidth, a.seamOrigin)
	}
	tt.Release(minimum)
}

func TestPanelAnimationResumesAfterPressWithoutMoving(t *testing.T) {
	a := testApp(t)
	holdDesktopJobs(t, a)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.Appearance.MotionPreference = "full"
	a.sidebar, a.files = true, false
	tt := ui.NewTester(a.View, 1800, 880)
	defer tt.Close()
	tt.Frame()
	a.setPanel(2, true)
	tt.Frame()
	tt.Advance(90 * time.Millisecond)
	if !a.panelAnimating(2) {
		t.Fatal("file panel did not start opening")
	}
	position := ui.Point{X: a.sidebarWidth, Y: 440}
	tt.Press(position, 0)
	tt.Advance(120 * time.Millisecond)
	if !a.seamDrag.active || a.seamDrag.moved {
		t.Fatalf("press was lost during opening: %+v", a.seamDrag)
	}
	tt.Release(position)
	tt.Advance(300 * time.Millisecond)
	if a.seamDrag.active || a.panelAnimating(2) || a.panelPainted[2] != a.filesWidth {
		t.Fatalf("incomplete opening: drag=%+v files=%v", a.seamDrag, a.panelPainted[2])
	}
}

func TestSidebarArrowStepPersists(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar divider missing")
	}
	start := a.sidebarWidth
	tt.ClickAt(divider.Center())
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if a.sidebarWidth <= start {
		t.Fatalf("Right did not widen the sidebar: %g from %g", a.sidebarWidth, start)
	}
	want := a.sidebarWidth
	tt.Frame()
	if a.sidebarWidth != want {
		t.Fatalf("the adopted step moved again: %g from %g", a.sidebarWidth, want)
	}
	if a.state.Settings.SidebarWidth != float64(want) {
		t.Fatalf("the step did not reach preferences: %g", a.state.Settings.SidebarWidth)
	}
}

func TestSidebarDragBouncesPastItsMaximum(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar divider missing")
	}
	handle := divider.Center()
	tt.Press(handle, 0)
	tt.MoveTo(ui.Point{X: handle.X + 300, Y: handle.Y})
	tt.Release(ui.Point{X: handle.X + 300, Y: handle.Y})
	if a.sidebarWidth != design.SidebarMax {
		t.Fatalf("the width stays at its limit, got %g", a.sidebarWidth)
	}
	tt.Advance(resizeBounceDuration / 3)
	if grip, ok := tt.Find("Divider"); !ok || grip.Center().X <= design.SidebarMax {
		t.Fatalf("the seam did not bounce past the limit: %+v", grip)
	}
	tt.Advance(resizeBounceDuration)
	if grip, ok := tt.Find("Divider"); !ok || grip.Center().X != design.SidebarMax {
		t.Fatalf("the bounce did not come home: %+v", grip)
	}
}

// A pane hidden and shown again must bounce at its limit: a latched edge
// from before it was hidden would swallow the second push.
func TestSplitResizeBouncesAgainAfterReset(t *testing.T) {
	var resize splitResize
	request := float32(500)
	var ctx *ui.Context
	tt := ui.NewTester(func() {
		ctx = ui.Current()
	}, 400, 300)
	sample := func() { resize.observe(request, design.SidebarMin, design.SidebarMax, false) }
	ctx.Post(sample)
	tt.Frame()
	first := resize.started
	if first.IsZero() {
		t.Fatal("the first push past the limit did not bounce")
	}
	tt.Advance(resizeBounceDuration)
	tt.Frame()
	resize.reset()
	ctx.Post(sample)
	tt.Frame()
	if resize.started.IsZero() {
		t.Fatal("a shown pane kept the edge latched from before it was hidden")
	}
}

// Dragging one pane must not write widths the user never dragged back over a
// width another surface changed.
func TestPaneSaveKeepsWidthsTheUserDidNotDrag(t *testing.T) {
	a := testApp(t)
	holdDesktopJobs(t, a)
	a.state.Settings.FilesWidth = 300
	a.filesWidth = 286 // as the window read it when it opened
	tt := ui.NewTester(a.View, 1320, 880)
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar divider missing")
	}
	handle := divider.Center()
	tt.Press(handle, 0)
	tt.MoveTo(ui.Point{X: handle.X + 40, Y: handle.Y})
	tt.Release(ui.Point{X: handle.X + 40, Y: handle.Y})
	tt.Advance(paneWidthSaveDelay)
	if len(queuedOperations[contracts.UpdateSettings](a)) != 1 {
		t.Fatalf("the resting drag should save once, got %d", len(queuedOperations[contracts.UpdateSettings](a)))
	}
	if queuedOperations[contracts.UpdateSettings](a)[0].Settings.FilesWidth != 300 {
		t.Fatalf("a sidebar drag rewrote the files width: %g", queuedOperations[contracts.UpdateSettings](a)[0].Settings.FilesWidth)
	}
	if queuedOperations[contracts.UpdateSettings](a)[0].Settings.SidebarWidth != float64(a.sidebarWidth) {
		t.Fatalf("the dragged width did not reach the store: %g", queuedOperations[contracts.UpdateSettings](a)[0].Settings.SidebarWidth)
	}
}

func TestEscapeRestoresTheWidthsADragStartedFrom(t *testing.T) {
	a := testApp(t)
	a.state.Settings.SidebarWidth = 240
	a.sidebarWidth = 240
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	// A drag that pushed the sidebar past its minimum closed the column; its
	// origin is the widths the drag started from, so Escape reopens it there.
	a.state.Settings.SidebarWidth = 240
	a.beginPaneDrag(paneSidebar)
	a.sidebarWidth = design.SidebarMin
	a.setPanel(0, false)
	if !a.cancelPaneDrag() {
		t.Fatal("a live drag was not restorable")
	}
	if got := a.state.Settings.SidebarWidth; got != 240 {
		t.Fatalf("sidebar width after escape = %v, want 240", got)
	}
	tt.Frame()
	if a.sidebarWidth != 240 {
		t.Fatalf("sidebar width did not return: %v", a.sidebarWidth)
	}
}

func TestEscapeWithoutADragLeavesPanesAlone(t *testing.T) {
	a := testApp(t)
	a.state.Settings.SidebarWidth = 240
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	if a.cancelPaneDrag() {
		t.Fatal("escape claimed a drag that never started")
	}
	if got := a.state.Settings.SidebarWidth; got != 240 {
		t.Fatalf("idle escape moved the sidebar to %v", got)
	}
}

func TestPaneDragEndForgetsItsOrigin(t *testing.T) {
	a := testApp(t)
	a.beginPaneDrag(paneSidebar)
	if !a.dragOrigin.known {
		t.Fatal("a moving divider did not record its origin")
	}
	// The gesture ended (committed, released or stepped by the keyboard): the
	// origin goes with it, so Escape cannot restore a size from an earlier drag.
	a.endPaneDrag()
	if a.dragOrigin.known {
		t.Fatal("a finished drag kept its origin")
	}
	if a.cancelPaneDrag() {
		t.Fatal("escape restored a drag that had already ended")
	}
}

func TestRightSeamMovesSessionCardWhileHeld(t *testing.T) {
	a := testApp(t)
	holdDesktopJobs(t, a)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.Appearance.ReduceMotion = true
	a.workspace.OpenSurface("changes")
	a.sidebar, a.right, a.files = true, true, false
	a.expanded["session-info-user"], a.expanded["session-info"] = true, true
	tt := ui.NewTester(a.View, 1800, 880)
	pane, ok := tt.Find("Tools workspace")
	if !ok {
		t.Fatal("missing tools")
	}
	label := "Branch changes"
	if a.currentSession().Branch == "" {
		label = "Changes"
	}
	card, ok := tt.Find(label)
	if !ok {
		t.Fatal("missing info card")
	}
	at := ui.Point{X: pane.X - 1, Y: pane.Center().Y}
	tt.Press(at, 0)
	for _, delta := range []float32{-40, -90, -30} {
		tt.MoveTo(ui.Point{X: at.X + delta, Y: at.Y})
		moved, ok := tt.Find(label)
		if !ok || moved.X-card.X != delta {
			t.Fatalf("drag %g: card %v -> %v", delta, card, moved)
		}
	}
	tt.Release(ui.Point{X: at.X - 30, Y: at.Y})
}

func TestPaneCloseKeepsReleasedWidthsAcrossSettingsAcknowledgements(t *testing.T) {
	for _, stage := range []string{"before debounce", "queued", "previous write accepted", "width accepted", "acknowledged"} {
		t.Run(stage, func(t *testing.T) {
			a := testApp(t)
			a.keepServiceOpen = true
			holdDesktopJobs(t, a)
			if stage == "previous write accepted" {
				a.state.Settings.FilesWidth = 352
				a.saveSettings()
				if _, err, readErr := a.runJob(<-a.jobs); err != nil || readErr != nil {
					t.Fatalf("previous save and read back: %v %v", err, readErr)
				}
			}
			tt := ui.NewTester(a.View, 1320, 880)
			divider, ok := tt.Find("Divider")
			if !ok {
				t.Fatal("missing divider")
			}
			start := divider.Center()
			end := ui.Point{X: start.X + 326 - a.sidebarWidth, Y: start.Y}
			tt.Press(start, 0)
			tt.MoveTo(end)
			tt.Release(end)
			if a.sidebarWidth != 326 {
				t.Fatalf("width = %v", a.sidebarWidth)
			}
			if stage != "before debounce" && stage != "previous write accepted" {
				tt.Advance(paneWidthSaveDelay)
				if len(queuedOperations[contracts.UpdateSettings](a)) != 1 {
					t.Fatal("expected one pending save")
				}
				if stage != "queued" {
					for len(a.jobs) > 0 {
						job := <-a.jobs
						if _, ok := job.Operation.(contracts.UpdateSettings); !ok {
							continue
						}
						s, err, readErr := a.runJob(job)
						if err != nil || readErr != nil {
							t.Fatalf("save and read back: %v %v", err, readErr)
						}
						if stage == "acknowledged" {
							a.apply(s)
							a.finishDispatchedCommand(job, nil)
						}
						break
					}
				}
			}
			s := desktopSnapshot(t, a.service).Settings
			s.RightPaneWidth = 503
			if stage == "acknowledged" {
				s.SidebarWidth = 317
			}
			desktopExecute(t, a.service, contracts.UpdateSettings{Settings: &s})
			a.Close()
			want := float64(326)
			if stage == "acknowledged" {
				want = 317
			}
			got := desktopSnapshot(t, a.service).Settings
			if got.SidebarWidth != want || got.RightPaneWidth != 503 || stage == "previous write accepted" && got.FilesWidth != 352 {
				t.Fatalf("after close sidebar/right/files = %v/%v/%v", got.SidebarWidth, got.RightPaneWidth, got.FilesWidth)
			}
		})
	}
}

func TestPaneEscapeKeepsOtherWriterAndEarlierRelease(t *testing.T) {
	for _, previous := range []bool{false, true} {
		t.Run(fmt.Sprint(previous), func(t *testing.T) {
			a := testApp(t)
			holdDesktopJobs(t, a)
			tt := ui.NewTester(a.View, 1320, 880)
			want := a.sidebarWidth
			if previous {
				if err := tt.Focus("Divider"); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeyRight)
				tt.Frame()
				if a.sidebarWidth == want {
					t.Fatal("key did not commit")
				}
				want = a.sidebarWidth
			}
			divider, ok := tt.Find("Divider")
			if !ok {
				t.Fatal("missing divider")
			}
			start := divider.Center()
			end := ui.Point{X: start.X + 52, Y: start.Y}
			tt.Press(start, 0)
			tt.MoveTo(end)
			if a.sidebarWidth == want || a.state.Settings.SidebarWidth != float64(want) {
				t.Fatal("preview did not stay separate from saved settings")
			}
			s := desktopSnapshot(t, a.service).Settings
			s.RightPaneWidth = 503
			desktopExecute(t, a.service, contracts.UpdateSettings{Settings: &s})
			a.apply(desktopSnapshot(t, a.service))
			tt.Key(0, ui.KeyEscape)
			tt.Release(end)
			tt.Advance(paneWidthSaveDelay)
			if a.sidebarWidth != want || a.state.Settings.RightPaneWidth != 503 {
				t.Fatalf("cancel: sidebar/right %v/%v", a.sidebarWidth, a.state.Settings.RightPaneWidth)
			}
			ops := queuedOperations[contracts.UpdateSettings](a)
			if (previous && len(ops) != 1) || (!previous && len(ops) != 0) {
				t.Fatalf("saved %d times", len(ops))
			}
			for _, op := range ops {
				desktopExecute(t, a.service, op)
			}
			got := desktopSnapshot(t, a.service).Settings
			if got.SidebarWidth != float64(want) || got.RightPaneWidth != 503 {
				t.Fatalf("stored sidebar/right %v/%v", got.SidebarWidth, got.RightPaneWidth)
			}
		})
	}
}
