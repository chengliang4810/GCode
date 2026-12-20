package desktop

import (
	"strconv"
	"strings"

	"gcode/internal/design"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A conversation seam is the divider between two conversation leaves
// (docs/workspace-split.md section 4). It moves the ratio of the split that drew
// it, exposes that ratio as a splitter, and writes the layout once the gesture
// ends: a drag previews every step, a release commits, Escape puts the tree back,
// a double click returns the split to half and half.
//
// Everything here is scoped to the conversation region: its own box is local to
// the column, so a seam inside it is not the shell's seam and never competes with
// one.
type paneSeamGesture struct {
	active bool
	moved  bool
	path   worklayout.Path
	// start is where the pointer pressed along the seam's axis, ratio the share
	// the split gave its first side then, span the split's extent on that axis,
	// and tree the tree the gesture began on: every preview ratio derives from
	// these, so a long drag never accumulates rounding drift.
	start float64
	ratio float64
	span  float64
	tree  worklayout.Tree
}

// paneSeamKeyStep is how far an arrow key moves a focused conversation seam, in
// points, the same step the shell's seams take.
const paneSeamKeyStep = float32(10)

// paneSeamKey names one conversation seam for tests, the pointer's cursor and
// assistive technology. The path of the split that drew it is stable across
// frames and only changes when the tree does.
func paneSeamKey(path worklayout.Path) string {
	if len(path) == 0 {
		return "root"
	}
	steps := make([]string, len(path))
	for i, step := range path {
		steps[i] = strconv.Itoa(step)
	}
	return strings.Join(steps, ".")
}

// paneSeamHover keeps the conversation seam the pointer rests on, so its handle
// can point at it, the way the shell's seams do.
func (a *App) paneSeamHover() *ui.Signal[string] {
	if a.hoveredPaneSeam == nil {
		a.hoveredPaneSeam = ui.NewSignal("")
	}
	return a.hoveredPaneSeam
}

// livePaneSeam finds the seam of a split as the tree draws it now: a preview
// moves the divider every frame, so a handle placed from the seam it was built
// with would trail behind the pointer.
func (a *App) livePaneSeam(path worklayout.Path, area worklayout.Rect) (worklayout.Seam, bool) {
	for _, seam := range worklayout.Seams(a.paneRegion().tree, area) {
		if samePath(seam.Path, path) {
			return seam, true
		}
	}
	return worklayout.Seam{}, false
}

// paneSeamAxis reports whether the seam runs vertically (and so moves sideways).
func paneSeamAxis(seam worklayout.Seam) (vertical bool) {
	return seam.Line.From.X == seam.Line.To.X
}

// paneSeamHit is the pointer target of one conversation seam: the handle's
// length along the seam, the documented hit width across it, offset by the
// region's own top edge.
func paneSeamHit(area worklayout.Rect, origin float32, seam worklayout.Seam) (ui.Rect, bool) {
	box, ok := seamHandleHit(area, seam.Handle())
	if !ok {
		return ui.Rect{}, false
	}
	box.Y += origin
	return box, true
}

// paneSeamShare is the share the split at path gives its first side, as the
// percentage assistive technology reads.
func (a *App) paneSeamShare(path worklayout.Path) float64 {
	ratio, ok := worklayout.SplitRatio(a.paneRegion().tree, path)
	if !ok {
		return 50
	}
	return ratio * 100
}

// sessionPaneSeamHandle places one conversation divider: its focus stop, its
// splitter role with the current ratio, the pointer that previews and commits a
// move, and the arrow keys that move it in one committed step.
func (a *App) sessionPaneSeamHandle(path worklayout.Path, area func() worklayout.Rect, origin float32, hovered *ui.Signal[string]) {
	key := paneSeamKey(path)
	vertical := func() bool {
		seam, ok := a.livePaneSeam(path, area())
		return ok && paneSeamAxis(seam)
	}
	hit := func() (ui.Rect, bool) {
		// The handle follows the seam as the ratio moves: a preview that put
		// the handle where the divider was would leave the pointer behind.
		seam, ok := a.livePaneSeam(path, area())
		if !ok {
			return ui.Rect{}, false
		}
		return paneSeamHit(area(), origin, seam)
	}
	grip := ui.Box().Key("pane-seam:"+key).Label(tr("Conversation divider")).Role(ui.RoleSplitter).Focusable().
		Range(0, 100, func() float64 { return a.paneSeamShare(path) }).
		Style(
			s.Position(s.Absolute),
			s.Left(func() float32 { r, _ := hit(); return r.X }),
			s.Top(func() float32 { r, _ := hit(); return r.Y }),
			s.Width(func() float32 { r, _ := hit(); return r.W }),
			s.Height(func() float32 { r, _ := hit(); return r.H }),
			s.Cursor(func() s.CursorShape {
				if vertical() {
					return s.CursorResizeEW
				}
				return s.CursorResizeNS
			}),
		).Hidden(func() bool {
		// A drop target takes the pointer while a payload is in flight
		// (section 4), and a seam the tree no longer has cannot be grabbed.
		if a.seamPayloadActive() {
			return true
		}
		_, ok := hit()
		return !ok
	})
	a.bindPaneSeamPointer(grip, path, area)
	grip.OnHover(func(in bool) {
		switch {
		case in:
			hovered.Set(key)
		case hovered.Peek() == key:
			hovered.Set("")
		}
	})
	grip.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		vertical := vertical()
		step := float32(0)
		switch {
		// A vertical seam moves left and right, a horizontal one up and down.
		case vertical && k.Key == ui.KeyLeft, !vertical && k.Key == ui.KeyUp:
			step = -paneSeamKeyStep
		case vertical && k.Key == ui.KeyRight, !vertical && k.Key == ui.KeyDown:
			step = paneSeamKeyStep
		default:
			return false
		}
		a.nudgePaneSeam(path, float64(step), area())
		return true
	})
}

// bindPaneSeamPointer turns a held pointer on a conversation seam into a
// previewed ratio change and commits it on release. The press records the tree
// and the ratio; the first move makes the drag the one Escape restores.
func (a *App) bindPaneSeamPointer(grip ui.Element, path worklayout.Path, area func() worklayout.Rect) {
	vertical := func() bool {
		seam, ok := a.livePaneSeam(path, area())
		return ok && paneSeamAxis(seam)
	}
	along := func(ev ui.PointerEvent) float64 {
		if vertical() {
			return float64(ev.Window.X)
		}
		return float64(ev.Window.Y)
	}
	grip.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			grip.Focus()
			if a.seamPayloadActive() {
				return
			}
			if ev.Clicks == 2 {
				a.resetPaneSeam(path)
				return
			}
			region := a.paneRegion()
			ratio, ok := worklayout.SplitRatio(region.tree, path)
			if !ok {
				return
			}
			axis, found := worklayout.SplitAxis(region.tree, path)
			rect, laid := worklayout.SplitRect(region.tree, area(), path)
			if !found || !laid || rect.Along(axis) <= 0 {
				return
			}
			a.paneSeam = paneSeamGesture{
				active: true, path: path, start: along(ev),
				ratio: ratio, span: rect.Along(axis), tree: region.tree,
			}
		case ui.PointerMove:
			if !a.paneSeam.active || !samePath(a.paneSeam.path, path) {
				return
			}
			gesture := a.paneSeam
			if !gesture.moved {
				gesture.moved = true
				a.paneSeam = gesture
				a.beginPaneDrag()
				origin := gesture.tree
				a.restorePaneSplit = func() {
					a.paneRegion().tree = origin
					a.paneSeam = paneSeamGesture{}
					a.markPaneLayout()
				}
				a.rememberPaneLayout(origin)
				// Leaf content keeps the size it had when the drag began: the
				// preview moves the divider, live surfaces reflow once on release.
				a.captureSettledLeaves(origin)
			}
			axis, _ := worklayout.SplitAxis(gesture.tree, path)
			a.previewPaneSeam(gesture, along(ev), axis, area())
		case ui.PointerRelease, ui.PointerCancel:
			if !a.paneSeam.active || !samePath(a.paneSeam.path, path) {
				return
			}
			gesture := a.paneSeam
			a.paneSeam = paneSeamGesture{}
			a.restorePaneSplit = nil
			if gesture.moved {
				a.commitPaneLayout()
			} else {
				a.resumePanelAnimation()
			}
			a.clearSettledRects()
			// The gesture is over: like the keyboard step, a release commits
			// and leaves no origin for a later Escape to restore.
			a.endPaneDrag()
		}
	})
}

// previewPaneSeam sets the split's ratio for this frame only. It always derives
// the ratio from where the gesture began, so the pointer's own travel decides the
// result and no rounding step is applied twice.
func (a *App) previewPaneSeam(gesture paneSeamGesture, at float64, axis worklayout.Axis, area worklayout.Rect) {
	ratio := gesture.ratio + (at-gesture.start)/gesture.span
	low, high, ok := worklayout.RatioLimits(gesture.tree, area, gesture.path, a.paneConstraints())
	if ok {
		ratio = min(max(ratio, low), high)
	}
	a.paneRegion().tree = worklayout.SetRatio(gesture.tree, gesture.path, ratio)
	a.markPaneLayout()
}

// nudgePaneSeam moves one split by a keyboard step and commits it as one change:
// the arrow keys are a layout operation like the pointer's drag, so they reach
// the same undo stack, and Escape never restores a step already taken.
func (a *App) nudgePaneSeam(path worklayout.Path, delta float64, area worklayout.Rect) {
	region := a.paneRegion()
	ratio, ok := worklayout.SplitRatio(region.tree, path)
	rect, laid := worklayout.SplitRect(region.tree, area, path)
	if !ok || !laid || rect.W <= 0 || rect.H <= 0 {
		return
	}
	axis, found := worklayout.SplitAxis(region.tree, path)
	if !found {
		return
	}
	span := rect.Along(axis)
	if span <= 0 {
		return
	}
	next := ratio + delta/span
	if low, high, fits := worklayout.RatioLimits(region.tree, area, path, a.paneConstraints()); fits {
		next = min(max(next, low), high)
	} else {
		next = min(max(next, 0), 1)
	}
	if next == ratio {
		return
	}
	a.rememberPaneLayout(region.tree)
	region.tree = worklayout.SetRatio(region.tree, path, next)
	a.markPaneLayout()
	a.commitPaneLayout()
}

// resetPaneSeam returns one split to half and half on a double click, clamped to
// what both sides can still take.
func (a *App) resetPaneSeam(path worklayout.Path) {
	region := a.paneRegion()
	if _, ok := worklayout.SplitRatio(region.tree, path); !ok {
		return
	}
	ratio := .5
	if low, high, ok := worklayout.RatioLimits(region.tree, a.conversationArea(), path, a.paneConstraints()); ok {
		ratio = min(max(ratio, low), high)
	}
	a.rememberPaneLayout(region.tree)
	region.tree = worklayout.SetRatio(region.tree, path, ratio)
	a.markPaneLayout()
	a.commitPaneLayout()
}

// samePath reports whether two paths name the same split.
func samePath(a, b worklayout.Path) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// paintPaneSeamHandles draws the capsules of the region's seams, in the shell's
// own colour, with the pointer's seam on the accent. at is the region box's
// window origin: the seams count from the box, the painter draws in the
// window.
func (a *App) paintPaneSeamHandles(p *ui.Painter, area worklayout.Rect, tree worklayout.Tree, origin float32, hovered string, at ui.Point) {
	color := design.WorkspaceSeam(a.palette)
	thickness := design.WorkspaceHandleHit - 2
	for _, seam := range worklayout.Seams(tree, area) {
		segment := seam.Handle()
		if !segment.OK {
			continue
		}
		handle := color
		if hovered == paneSeamKey(seam.Path) || a.paneSeam.active && samePath(a.paneSeam.path, seam.Path) {
			handle = a.palette.Accent
		}
		if paneSeamAxis(seam) {
			p.Fill(shiftMark(ui.Rect{
				X: float32(segment.Line.From.X) - thickness/2, Y: origin + float32(segment.Grip.Start),
				W: thickness, H: float32(segment.Grip.Len()),
			}, at), handle, thickness/2)
			continue
		}
		p.Fill(shiftMark(ui.Rect{
			X: float32(segment.Grip.Start), Y: origin + float32(segment.Line.From.Y) - thickness/2,
			W: float32(segment.Grip.Len()), H: thickness,
		}, at), handle, thickness/2)
	}
}
