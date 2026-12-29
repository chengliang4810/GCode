package desktop

import (
	"math"
	"time"

	"gcode/internal/design"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Reversals travel only the remaining distance. Never ease a live drag.
const (
	panelTweenBase = 200 * time.Millisecond
	panelTweenMin  = 80 * time.Millisecond
	panelTweenMax  = 240 * time.Millisecond
)

var (
	panelEnterEase = ui.CubicBezier(.165, .84, .44, 1)
	panelLeaveEase = ui.CubicBezier(.32, .72, 0, 1)
)

// panelWidthTween eases one column between two widths. The endpoint is read
// from the live target every frame, so a column lands where its layout puts it
// even if a neighbour changed the target mid-flight.
type panelWidthTween struct {
	running  bool
	from     float32
	started  time.Time
	duration time.Duration
	closing  bool
}

func (t *panelWidthTween) begin(now time.Time, from, to float32, reduced bool) {
	if reduced || math.Abs(float64(to-from)) < 0.5 {
		t.running = false
		return
	}
	distance := math.Abs(float64(to - from))
	duration := time.Duration(float64(panelTweenBase) * math.Sqrt(distance/256))
	t.running = true
	t.from = from
	t.started = now
	t.closing = to < from
	if t.closing {
		duration = duration * 4 / 5
	}
	t.duration = min(max(duration, panelTweenMin), panelTweenMax)
}

// value is the width to paint this frame. target is the width the layout asks
// for now; a finished or absent tween is exactly the target.
func (t *panelWidthTween) value(now time.Time, target float32) float32 {
	if !t.running {
		return target
	}
	elapsed := now.Sub(t.started)
	if elapsed >= t.duration {
		t.running = false
		return target
	}
	progress := min(max(float32(elapsed)/float32(t.duration), 0), 1)
	ease := panelEnterEase
	if t.closing {
		ease = panelLeaveEase
	}
	return t.from + (target-t.from)*ease(progress)
}

// panelContentWidth is the width a pane lays its content out at while its
// column eases: opening lays out at the destination and closing keeps the
// current layout, so the moving edge reveals the pane instead of reflowing it
// on every frame. A resize between two open widths follows the destination.
func panelContentWidth(current, from, to float32) float32 {
	switch {
	case from < 0.5:
		return to
	case to < 0.5:
		return max(current, from)
	default:
		return to
	}
}

// paintPanels is the allocation the frame draws: the widths being tweened
// take the place of the settled ones, and the conversation keeps the rest.
func paintPanels(viewport float32, painted [3]float32, fit panelAllocation) panelWidths {
	var width panelWidths
	if fit.Sidebar {
		width.Sidebar = min(max(painted[0], 0), max(0, fit.SidebarLimit))
	}
	available := max(0, viewport-width.Sidebar)
	if fit.Files {
		width.Files = min(max(painted[2], 0), max(0, available))
	}
	available -= width.Files
	if fit.Right {
		width.Right = min(max(painted[1], 0), max(0, available))
	}
	width.Chat = max(0, available-width.Right)
	return width
}

// layoutPanels advances the panel tweens and records this frame's columns.
// Resting targets come from the settled allocation; a panel the fit hides
// settles at zero. A panel that is still closing stays in the fit until its
// column reaches zero, so its neighbours expand as it leaves.
func (a *App) layoutPanels(viewport float32, open [3]bool, reduced bool) {
	c := ui.Current()
	resting := allocatePanels(viewport, a.sidebarWidth, a.filesWidth, a.rightWidth, a.fit, a.rightExpanded)
	var targets [3]float32
	if open[0] && a.fit.Sidebar {
		targets[0] = resting.Sidebar
	}
	if open[1] && a.fit.Right {
		targets[1] = resting.Right
	}
	if open[2] && a.fit.Files {
		targets[2] = resting.Files
	}
	if !a.panelReady {
		// The first frame of a page has no earlier width to ease from.
		a.panelReady = true
		a.panelTween = [3]panelWidthTween{}
		a.panelPainted, a.panelMotion = targets, [3]bool{}
	}
	now := c.Now()
	for i := range a.panelTween {
		if a.panelMotion[i] || reduced && a.panelTween[i].running {
			a.panelMotion[i] = false
			a.panelTween[i].begin(now, a.panelPainted[i], targets[i], reduced)
			a.panelContent[i] = panelContentWidth(a.panelPainted[i], a.panelPainted[i], targets[i])
		}
		a.panelPainted[i] = a.panelTween[i].value(now, targets[i])
		if a.panelTween[i].running {
			// Keep the column in the layout until it has finished leaving.
			switch i {
			case 0:
				a.fit.Sidebar = true
			case 1:
				a.fit.Right = true
			case 2:
				a.fit.Files = true
			}
		}
	}
	if a.panelAnimating(0) {
		viewport = float32(a.panelArea(a.panelPainted[0]).W)
	}
	a.frameColumns = paintPanels(viewport, a.panelPainted, a.fit)
}

// workspaceTakeover reports the workspace owning the whole column: not
// while its widening tween still shows the conversation leaving.
func (a *App) workspaceTakeover() bool {
	return a.fit.Right && a.rightExpanded && !a.panelAnimating(1)
}

// Only a change of panes, their clipping wrappers or the chat minimum
// requires a new tree. Widths alone follow the same bindings as a drag.
func (a *App) panelStructure() [8]bool {
	w := a.frameColumns
	return [8]bool{
		w.Sidebar > .5, w.Chat > .5, w.Right > .5, w.Files > .5,
		a.fit.Right && w.Chat < design.ChatMin,
		a.panelAnimating(0), a.panelAnimating(1), a.panelAnimating(2),
	}
}

func (a *App) animatePanels(ui.Frame) bool {
	if !a.panelReady || a.seamDrag.active || a.paneSeam.active {
		return false
	}
	before := a.panelStructure()
	a.updatePanelWidths(a.shellWidth, a.reduceMotion())
	if a.panelStructure() != before {
		if !a.sidebarUI.footerPressed {
			a.refreshPanelLayout()
			return false
		}
		a.sidebarUI.footerLayoutPending = true
	}
	a.markShellLayout()
	return a.panelAnimating(0) || a.panelAnimating(1) || a.panelAnimating(2)
}

func (a *App) advancePanelFrame() {
	// Rebuilding the pressed splitter drops pointer capture before release.
	if a.seamDrag.active || a.paneSeam.active {
		return
	}
	a.resumePanelAnimation()
}

func (a *App) resumePanelAnimation() {
	if a.panelAnimating(0) || a.panelAnimating(1) || a.panelAnimating(2) || !a.sidebarResize.started.IsZero() {
		a.refreshPanelLayout()
	}
}

func (a *App) panelAnimating(which int) bool { return a.panelTween[which].running }

// panelContentBox lays a moving pane's content out at the width it held when
// the tween began, so the column's clipped edge reveals it instead of
// reflowing it every frame. The wrapper must keep the parent's full height as
// well, so growing lists and bottom-anchored controls retain their layout.
// A resting pane builds its content directly.
func (a *App) panelContentBox(which int, build func()) {
	if !a.panelAnimating(which) {
		build()
		return
	}
	width := a.panelContent[which]
	if which == 0 {
		width = max(0, width-1)
	}
	ui.Box().Style(s.Dynamic(func() s.Attr {
		a.shellRevisionSignal().Get()
		if !a.panelAnimating(which) {
			return s.Width(s.Fill)
		}
		return s.Width(width)
	}), s.Height(s.Fill), s.NoShrink(true), s.Overflow(s.Clip)).Children(build)
}
