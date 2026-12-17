package desktop

import (
	"context"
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

type paneSaveRecordingService struct {
	contracts.Service
	saved []contracts.Settings
}

func (s *paneSaveRecordingService) Execute(ctx context.Context, command contracts.Command) error {
	if command.Kind == "settings.update" && command.Settings != nil {
		s.saved = append(s.saved, *command.Settings)
	}
	return s.Service.Execute(ctx, command)
}

func TestSidebarDragSavesOnceTheDragRests(t *testing.T) {
	a := testApp(t, "default")
	recorder := &paneSaveRecordingService{Service: a.service}
	a.service = recorder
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
	if len(recorder.saved) != 0 {
		t.Fatalf("the drag saved on its way: %d settings writes", len(recorder.saved))
	}
	tt.Advance(paneWidthSaveDelay)
	if len(recorder.saved) != 1 {
		t.Fatalf("the resting drag should save once, got %d", len(recorder.saved))
	}
	if recorder.saved[0].SidebarWidth != float64(width) {
		t.Fatalf("the resting width did not reach the store: %g", recorder.saved[0].SidebarWidth)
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
				a := testApp(t, "default")
				recorder := &paneSaveRecordingService{Service: a.service}
				a.service = recorder
				a.selectSession("chat-0")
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
				if len(recorder.saved) == 0 {
					t.Fatal("dragged width was not saved")
				}
				saved := recorder.saved[len(recorder.saved)-1]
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
func TestSidebarArrowStepPersists(t *testing.T) {
	a := testApp(t, "default")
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
	a := testApp(t, "default")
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
	if a.visibleSidebarWidth <= design.SidebarMax {
		t.Fatalf("the seam did not bounce past the limit, got %g", a.visibleSidebarWidth)
	}
	tt.Advance(resizeBounceDuration)
	if a.visibleSidebarWidth != design.SidebarMax {
		t.Fatalf("the bounce did not come home, got %g", a.visibleSidebarWidth)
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
	a := testApp(t, "default")
	recorder := &paneSaveRecordingService{Service: a.service}
	a.service = recorder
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
	if len(recorder.saved) != 1 {
		t.Fatalf("the resting drag should save once, got %d", len(recorder.saved))
	}
	if recorder.saved[0].FilesWidth != 300 {
		t.Fatalf("a sidebar drag rewrote the files width: %g", recorder.saved[0].FilesWidth)
	}
	if recorder.saved[0].SidebarWidth != float64(a.sidebarWidth) {
		t.Fatalf("the dragged width did not reach the store: %g", recorder.saved[0].SidebarWidth)
	}
}

func TestEscapeRestoresTheWidthsADragStartedFrom(t *testing.T) {
	a := testApp(t, "default")
	a.state.Settings.SidebarWidth = 240
	a.sidebarWidth, a.sidebarContentWidth = 240, 240
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	// A drag that pushed the sidebar past its minimum closed the column; its
	// origin is the widths the drag started from, so Escape reopens it there.
	a.state.Settings.SidebarWidth = 240
	a.beginPaneDrag()
	a.sidebarWidth = design.SidebarMin
	a.state.Settings.SidebarWidth = float64(design.SidebarMin)
	a.setPanel(0, false)
	// TODO(mygo 1.0): cancelPaneDrag reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if !a.cancelPaneDrag(nil) {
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
	a := testApp(t, "default")
	a.state.Settings.SidebarWidth = 240
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	// TODO(mygo 1.0): cancelPaneDrag reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if a.cancelPaneDrag(nil) {
		t.Fatal("escape claimed a drag that never started")
	}
	if got := a.state.Settings.SidebarWidth; got != 240 {
		t.Fatalf("idle escape moved the sidebar to %v", got)
	}
}

func TestADragOriginExpiresWithTheFrameThatMovedIt(t *testing.T) {
	a := testApp(t, "default")
	a.beginPaneDrag()
	if !a.dragOrigin.known {
		t.Fatal("a moving divider did not record its origin")
	}
	// The pointer stopped moving: the next frame drops the origin, so Escape
	// cannot restore a size from a drag that ended earlier.
	a.dragMovedFrame = false
	a.endPaneDragFrame(a.dragMovedFrame)
	if a.dragOrigin.known {
		t.Fatal("a finished drag kept its origin")
	}
	// TODO(mygo 1.0): cancelPaneDrag reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if a.cancelPaneDrag(nil) {
		t.Fatal("escape restored a drag that had already ended")
	}
}
