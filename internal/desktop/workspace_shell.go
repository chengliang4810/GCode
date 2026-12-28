package desktop

import (
	"maps"

	"gcode/internal/design"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A shellOverride swaps the shell's leaves, frame and seams for a test of the
// renderer: an arbitrary tree (a T or a cross junction) never arrives from the
// window's own column chain.
type shellOverride struct {
	panes []shellPane
	frame func() panelFrame
	seams func() []shellSeam
}

// A shellPane is one leaf of the workspace shell. worklayout.Layout places it;
// the caller only builds its content.
type shellPane struct {
	ID    worklayout.PaneID
	Label string
	Build func()
}

// A shellSeam is one divider between two leaves. The shell draws it 1px wide in
// the colour of its own outline, and puts its handle in the middle of the
// longest crossing-free part of the line (worklayout.Seam).
type shellSeam struct {
	Width     paneDirty
	Line      worklayout.Line
	Crossings []float64
	// Key names the seam for tests, the pointer's cursor and assistive
	// technology; it is stable across frames. Label overrides the
	// screen-reader name (empty means the shared divider name).
	Key   string
	Label string
	// Begin is called when the pointer presses the handle, Drag reports the
	// distance it then travelled along the seam while held, Commit that it
	// was released, and Reset a double click on the handle.
	Begin  func()
	Drag   func(delta float32)
	Commit func()
	Reset  func()
}

// shellSeamDrag is the one divider drag that can be in flight. A press records
// where it started; the first move turns the press into a pane drag, which is
// what Escape restores and what a release commits.
type shellSeamDrag struct {
	key    string
	start  float64
	active bool
	moved  bool
}

// workspaceShellView draws the workspace's leaves and seams. Every leaf is
// square and the shell clips it to its rounded corners; the seams and the
// shell's outline share one width and one colour, so no divider reads as two
// lines.
//
// A live drag changes the leaf geometry without rebuilding the view: the
// leaves and the handles read their boxes from reactive attributes that
// re-evaluate on the shell revision, so the pointer keeps the capture it
// pressed. A rebuilt view would drop it after the first move, because MyGo
// gives every rebuilt element a new node.
func (a *App) workspaceShellView() {
	// The layout's own keys (section 11): the next and previous conversation
	// leaf, and one step back through the layout's undo stack. Ctrl+Alt keeps
	// them clear of the text fields' own Ctrl+Z and of the terminal's
	// Ctrl+arrow word jumps.
	ui.Shortcut(ui.Ctrl|ui.Alt, ui.KeyRight, func() { a.focusPaneBy(1) })
	ui.Shortcut(ui.Ctrl|ui.Alt, ui.KeyLeft, func() { a.focusPaneBy(-1) })
	ui.Shortcut(ui.Ctrl|ui.Alt, ui.KeyZ, func() { a.undoPaneLayout(ui.Current()) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyT, func() {
		if a.panes != nil {
			if state := a.leafWorkspaces[a.panes.active]; state != nil && state.ReopenClosedBrowser() {
				return
			}
		}
		if a.workspace != nil {
			a.workspace.ReopenClosedBrowser()
		}
	})
	revision := a.shellRevisionSignal()
	hover := a.seamHover()
	shell := ui.Box().Key("workspace-shell").Style(
		style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0),
		style.Radius(design.WorkspaceShellRadius), style.Overflow(style.Clip),
	)
	shell.DrawOver(func(p *ui.Painter, r ui.Rect) {
		a.paintShellSeams(p, r, a.liveSeams(), hover.Peek())
	})
	panes := a.shellPanes
	if a.shellOverride != nil {
		panes = a.shellOverride.panes
	}
	shell.Children(func() {
		for _, pane := range panes {
			a.shellPaneView(revision, pane)
		}
		for _, seam := range a.liveSeams() {
			a.shellSeamHandle(revision, seam, hover)
		}
		if a.shellOverlay != nil {
			// The title bar's overlay covers the conversation's side of the
			// shell and follows the sidebar's live width, as it always has.
			ui.Box().Key("workspace-overlay").Style(
				style.Position(style.Absolute),
				style.Left(func() float32 { revision.Get(); return a.liveWidths().Sidebar }),
				style.Width(func() float32 {
					revision.Get()
					return float32(max(a.shellWidth-a.liveWidths().Sidebar, 0))
				}),
				// The overlay's row hangs below a zero-height frame: the
				// container must not cover the panes it floats over, or the
				// pointer would land on it instead of the content below it.
				style.Top(0), style.Height(0), style.Overflow(style.Visible),
			).Children(a.shellOverlay)
		}
		ui.Effect(func() {
			hover.Get()
			revision.Get()
			shell.Repaint()
		})
	})
}

// shellPaneView places one leaf. Its box keeps the leaf's rectangle, so a pane
// header or a test reads the same geometry the tree laid out; the shell's
// rounded clip is what keeps content out of the arc.
func (a *App) shellPaneView(revision *ui.Signal[uint64], pane shellPane) {
	rect := func() worklayout.Rect {
		revision.Get()
		return a.liveFrame().Rects[pane.ID]
	}
	leaf := ui.Box().Key("pane:"+string(pane.ID)).Style(
		style.Position(style.Absolute),
		style.Left(func() float32 { return float32(rect().X) }),
		style.Top(func() float32 { return float32(rect().Y) }),
		style.Width(func() float32 { return float32(rect().W) }),
		style.Height(func() float32 { return float32(rect().H) }),
		style.Overflow(style.Clip), style.MinWidth(0), style.MinHeight(0),
	)
	if pane.Label != "" {
		leaf.Label(pane.Label)
	}
	leaf.Children(func() {
		// The content keeps the size it had when the drag started, while the
		// leaf around it follows the pointer (section 4). A terminal that
		// re-laid itself out on every frame would resize its pty on every
		// frame, which makes vim, htop and progress bars flicker: it must
		// learn its new size once, after the pointer lets go.
		inner := ui.Box().Style(
			style.Width(func() float32 { return float32(a.settledPaneBox(pane.ID, rect()).W) }),
			style.Height(func() float32 { return float32(a.settledPaneBox(pane.ID, rect()).H) }),
			style.MinWidth(0), style.MinHeight(0), style.NoShrink(true),
		)
		inner.Children(pane.Build)
	})
}

// settledPaneSize is the box a leaf's content lays itself out in: the size it
// had when a seam drag started, so a preview moves the divider without
// reflowing what is inside, and the live size otherwise. The second value is
// the one the leaf's content must commit: a release is the only moment a
// terminal hears about its new width.
func (a *App) settledPaneBox(id worklayout.PaneID, live worklayout.Rect) worklayout.Rect {
	// The tools column is where a terminal lives: its pty must hear about a
	// new width once, not on every frame. The sidebar and the files dock
	// reflow with their own scroll on each frame, so they keep following it.
	if a.seamDrag.active && id == columnRight {
		if settled, ok := a.settledRects[id]; ok {
			return settled
		}
	}
	return live
}

// captureSettledRects records what every leaf's content was laid out at when a
// drag began, which is the size the preview keeps. The conversation column's
// leaves are captured too, so a terminal or workspace leaf inside it keeps its
// content size while a shell seam previews (section 4).
func (a *App) captureSettledRects() {
	frame := a.liveFrame()
	a.settledRects = make(map[worklayout.PaneID]worklayout.Rect, len(frame.Rects))
	maps.Copy(a.settledRects, frame.Rects)
	a.captureSettledLeaves(a.paneRegion().tree)
}

// captureSettledLeaves records what each conversation-column leaf's content
// was laid out at when a seam drag began. It lays the leaves out exactly where
// the view draws them: a lone conversation leaf (including the active leaf a
// narrow column degrades to) fills the whole conversation column, while an
// arrangement with headers starts below the title band (section 3).
func (a *App) captureSettledLeaves(tree worklayout.Tree) {
	a.settledLeaves = nil
	if tree == nil {
		return
	}
	shown := a.paneShownTree(tree)
	a.settledLeaves = worklayout.Layout(shown, a.paneLeafArea(shown))
}

// clearSettledRects lets the content take the committed size: the release is
// the one moment the panes reflow to what the pointer asked for.
func (a *App) clearSettledRects() {
	a.settledRects = nil
	a.settledLeaves = nil
}

// panePreviewing reports a seam drag whose divider currently moves without
// committing: the preview moves leaf boxes while every leaf's content keeps
// its settled size until the gesture ends (section 4).
func (a *App) panePreviewing() bool {
	return a.seamDrag.active && a.seamDrag.moved || a.paneSeam.active && a.paneSeam.moved
}

// settledLeafContent is the size one conversation-column leaf's content keeps
// while a seam previews: the size it had when the drag started, so a terminal
// or workspace surface never reflows (and a terminal never resizes its pty)
// until the release commits the new width.
func (a *App) settledLeafContent(id worklayout.PaneID, live worklayout.Rect) worklayout.Rect {
	if a.panePreviewing() {
		if settled, ok := a.settledLeaves[id]; ok {
			return settled
		}
	}
	return live
}

// shellSeamHandle places one pointer target and one focus stop per seam. The
// target covers the handle only: the edge segments of a seam never respond, and
// the cross anchor at a crossing never does.
func (a *App) shellSeamHandle(revision *ui.Signal[uint64], seam shellSeam, hover *ui.Signal[string]) {
	if seam.Drag == nil {
		return
	}
	key := seam.Key
	vertical := seam.Line.From.X == seam.Line.To.X
	hit := func() (ui.Rect, bool) {
		revision.Get()
		segment, ok := a.liveSegment(key)
		if !ok {
			return ui.Rect{}, false
		}
		return seamHandleHit(a.shellViewport(), segment)
	}
	cursor := style.CursorResizeEW
	if !vertical {
		cursor = style.CursorResizeNS
	}
	label := seam.Label
	if label == "" {
		label = tr("Divider")
	}
	grip := ui.Box().Key("seam:"+key).Label(label).Role(ui.RoleSplitter).Focusable().Style(
		style.Position(style.Absolute),
		style.Left(func() float32 { r, _ := hit(); return r.X }),
		style.Top(func() float32 { r, _ := hit(); return r.Y }),
		style.Width(func() float32 { r, _ := hit(); return r.W }),
		style.Height(func() float32 { r, _ := hit(); return r.H }),
		style.Cursor(cursor),
	).Hidden(func() bool {
		// A drop target takes the pointer while a payload is in flight
		// (section 4), so the handle steps aside and the leaf under it
		// resolves the drop.
		if a.seamPayloadActive() {
			return true
		}
		_, ok := hit()
		return !ok
	})
	a.bindSeamPointer(grip, seam, vertical)
	grip.OnHover(func(in bool) {
		switch {
		case in:
			hover.Set(key)
		case hover.Peek() == key:
			hover.Set("")
		}
	})
	grip.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		step := float32(0)
		switch {
		// A vertical seam is moved left and right, a horizontal one up and down.
		case vertical && k.Key == ui.KeyLeft, !vertical && k.Key == ui.KeyUp:
			step = -seamKeyStep
		case vertical && k.Key == ui.KeyRight, !vertical && k.Key == ui.KeyDown:
			step = seamKeyStep
		default:
			return false
		}
		// A key step is one committed move: it keeps no drag origin, so the
		// next Escape cannot restore an earlier drag.
		if seam.Begin != nil {
			seam.Begin()
		}
		seam.Drag(step)
		if seam.Commit != nil {
			seam.Commit()
		}
		a.endPaneDrag()
		return true
	})
}

// seamKeyStep is how far an arrow key moves a focused seam, in points.
const seamKeyStep = float32(10)

func (a *App) finishShellDrag() {
	a.seamDrag = shellSeamDrag{}
	a.clearSettledRects()
	a.endPaneDrag()
}

// bindSeamPointer turns a held pointer on the handle into a preview drag, and
// commits it on release; a double click resets the seam's ratio.
func (a *App) bindSeamPointer(grip ui.Element, seam shellSeam, vertical bool) {
	along := func(ev ui.PointerEvent) float64 {
		if vertical {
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
			// A drag payload's drop target wins over a seam handle while one
			// is in flight (section 4).
			if a.seamPayloadActive() {
				return
			}
			if ev.Clicks == 2 && seam.Reset != nil {
				seam.Reset()
				return
			}
			a.seamDrag = shellSeamDrag{key: seam.Key, start: along(ev), active: true}
			if seam.Begin != nil {
				seam.Begin()
			}
		case ui.PointerMove:
			if !a.seamDrag.active || a.seamDrag.key != seam.Key {
				return
			}
			if !a.seamDrag.moved {
				a.seamDrag.moved = true
				a.beginPaneDrag(seam.Width)
				// The content keeps the size it had before the first move,
				// so the preview only moves the divider (section 4).
				a.captureSettledRects()
			}
			seam.Drag(float32(along(ev) - a.seamDrag.start))
		case ui.PointerRelease, ui.PointerCancel:
			if !a.seamDrag.active || a.seamDrag.key != seam.Key {
				return
			}
			moved := a.seamDrag.moved
			a.finishShellDrag()
			if moved && seam.Commit != nil {
				seam.Commit()
			} else {
				a.resumePanelAnimation()
			}
			a.markShellLayout()
		}
	})
}

// liveFrame lays out the columns as this frame draws them. A live drag's
// preview widths override the settled allocation until the drag is committed.
func (a *App) liveFrame() panelFrame {
	if a.shellOverride != nil {
		return a.shellOverride.frame()
	}
	fit, widths := a.fit, a.liveWidths()
	if a.shellPage {
		// A page of its own takes the room the conversation columns would.
		fit.Right, fit.Files = false, false
		widths = panelWidths{Sidebar: widths.Sidebar, Chat: widths.Chat + widths.Right + widths.Files}
	}
	return panelFrameOfWidths(widths, fit, float64(max(a.shellWidth, 0)), float64(max(a.shellHeight, 0)))
}

func (a *App) trackedWidths() panelWidths {
	a.shellRevisionSignal().Get()
	return a.liveWidths()
}

// liveWidths is the columns' width this frame: the painted ones at rest, and
// the pointer's preview while a seam drag is held.
func (a *App) liveWidths() panelWidths {
	if a.seamDrag.active && a.seamDrag.moved {
		// The settled allocation still holds the cap the window gave the
		// sidebar before the drag moved it; a live drag re-settles the same
		// allocation at the widths the pointer is asking for.
		fit := a.fit
		fit.SidebarLimit = max(a.shellWidth, 0)
		return settledWidths(a.shellWidth, a.sidebarWidth, a.filesWidth, a.rightWidth, fit, a.rightExpanded)
	}
	return a.frameColumns
}

// shellViewport is the window box the live frame lays out in.
func (a *App) shellViewport() worklayout.Rect {
	return worklayout.Rect{W: float64(max(a.shellWidth, 0)), H: float64(max(a.shellHeight, 0))}
}

// liveSeams is the dividers of this frame: their lines come from the live
// layout, their callbacks read the live widths, so a drag never captures a
// stale column set.
func (a *App) liveSeams() []shellSeam {
	if a.shellOverride != nil {
		return a.shellOverride.seams()
	}
	return a.workspaceSeams(a.liveFrame(), a.shellViewport())
}

// liveSegment is the live handle of the seam named key.
func (a *App) liveSegment(key string) (worklayout.Segment, bool) {
	for _, seam := range a.liveSeams() {
		if seam.Key == key {
			return worklayout.HandleSegment(seam.Line, seam.Crossings), true
		}
	}
	return worklayout.Segment{}, false
}

// shellRevisionSignal marks a live drag's changes: the shell's reactive
// attributes and its painter follow it without rebuilding the view.
func (a *App) shellRevisionSignal() *ui.Signal[uint64] {
	if a.shellRevision == nil {
		a.shellRevision = ui.NewSignal(uint64(0))
	}
	return a.shellRevision
}

// markShellLayout repaints the shell for a live drag's preview.
func (a *App) markShellLayout() {
	if a.seamDrag.active && a.seamDrag.moved {
		// Updating the projected width must not remount the captured splitter.
		a.chatWidth = a.liveWidths().Chat
	}
	revision := a.shellRevisionSignal()
	revision.Set(revision.Peek() + 1)
}

// paintShellSeams draws the seams, their cross anchors and their handles over
// the leaves, then the shell's own outline: one colour and one width for the
// outline and for every seam.
func (a *App) paintShellSeams(p *ui.Painter, origin ui.Rect, seams []shellSeam, hovered string) {
	area := a.shellViewport()
	seamColor := design.WorkspaceSeam(a.palette)
	at := func(v float64) float32 { return origin.X + float32(v) - float32(area.X) }
	down := func(v float64) float32 { return origin.Y + float32(v) - float32(area.Y) }
	width := design.WorkspaceShellBorder
	anchor := design.WorkspaceAnchorLength / 2
	for _, seam := range seams {
		line := seam.Line
		vertical := line.From.X == line.To.X
		if vertical {
			y0, y1 := down(line.From.Y), down(line.To.Y)
			p.Fill(ui.Rect{X: at(line.From.X) - width/2, Y: y0, W: width, H: y1 - y0}, seamColor, 0)
		} else {
			x0, x1 := at(line.From.X), at(line.To.X)
			p.Fill(ui.Rect{X: x0, Y: down(line.From.Y) - width/2, W: x1 - x0, H: width}, seamColor, 0)
		}
		for _, crossing := range worklayout.HandleSegment(line, seam.Crossings).Crossings {
			if vertical {
				cy := down(crossing)
				p.Fill(ui.Rect{X: at(line.From.X) - anchor, Y: cy - width/2, W: 2 * anchor, H: width}, seamColor, 0)
				p.Fill(ui.Rect{X: at(line.From.X) - width/2, Y: cy - anchor, W: width, H: 2 * anchor}, seamColor, 0)
			} else {
				cx := at(crossing)
				p.Fill(ui.Rect{X: cx - anchor, Y: down(line.From.Y) - width/2, W: 2 * anchor, H: width}, seamColor, 0)
				p.Fill(ui.Rect{X: cx - width/2, Y: down(line.From.Y) - anchor, W: width, H: 2 * anchor}, seamColor, 0)
			}
		}
		segment := worklayout.HandleSegment(line, seam.Crossings)
		if !segment.OK {
			continue
		}
		handle := seamColor
		if hovered == seam.Key || a.seamDrag.active && a.seamDrag.key == seam.Key {
			handle = a.palette.Accent
		}
		thickness := design.WorkspaceHandleWidth
		if vertical {
			p.Fill(ui.Rect{X: at(line.From.X) - thickness/2, Y: down(segment.Grip.Start), W: thickness, H: float32(segment.Grip.Len())}, handle, thickness/2)
		} else {
			p.Fill(ui.Rect{X: at(segment.Grip.Start), Y: down(line.From.Y) - thickness/2, W: float32(segment.Grip.Len()), H: thickness}, handle, thickness/2)
		}
	}
	p.Border(origin, seamColor, design.WorkspaceShellBorder, design.WorkspaceShellRadius)
}

// seamHandleHit is the pointer target of one seam handle, in the shell's own
// coordinates: the usable span along the seam, the hit width across it.
func seamHandleHit(area worklayout.Rect, segment worklayout.Segment) (ui.Rect, bool) {
	if !segment.OK {
		return ui.Rect{}, false
	}
	vertical := segment.Line.From.X == segment.Line.To.X
	local := func(v float64, base float64) float32 { return float32(v - base) }
	thickness := design.WorkspaceHandleHit
	span := segment.DragSpan()
	length := float32(span.Len())
	if vertical {
		return ui.Rect{X: local(segment.Line.From.X, area.X) - thickness/2, Y: local(span.Start, area.Y), W: thickness, H: length}, true
	}
	return ui.Rect{X: local(span.Start, area.X), Y: local(segment.Line.From.Y, area.Y) - thickness/2, W: length, H: thickness}, true
}

// seamPayloadActive reports whether a drag payload is in flight: a pane drag
// (section 7) or a workbench file drag. A drop target has the pointer then,
// not a seam handle.
func (a *App) seamPayloadActive() bool {
	// The signals are read before they are compared, so a handle reading this
	// from a reactive attribute follows either drag starting and ending: a pane
	// payload, a workbench file row or a workbench tab chip.
	pane, file, tab := a.paneDragActive(), a.fileDragActive(), a.tabDragActive()
	return pane || file || tab
}

// seamHover keeps the seam the pointer rests on, so the handle can point at it.
func (a *App) seamHover() *ui.Signal[string] {
	if a.hoveredSeam == nil {
		a.hoveredSeam = ui.NewSignal("")
	}
	return a.hoveredSeam
}
