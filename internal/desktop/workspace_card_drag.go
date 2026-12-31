package desktop

import (
	"math"
	"time"

	"gcode/internal/design"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	paneSlideTime = 170 * time.Millisecond
	paneSnapTime  = 140 * time.Millisecond
)

// The top row shares space with the window controls. Animate the clearance
// with the card so neighbouring titles never slide underneath a button.
type cardPosition struct {
	worklayout.Rect
	left, right float32
}

func (a *App) cardPosition(box worklayout.Rect) cardPosition {
	left, right := a.paneHeaderInsets(ui.Untrack(ui.Current().TitleBar().Get), box)
	chat := a.liveFrame().Rects[columnChat]
	box.X -= chat.X
	box.Y -= chat.Y
	return cardPosition{Rect: box, left: left, right: right}
}

// All hit testing uses the slots at pickup. A moving neighbour must not
// change the target under a stationary pointer.
type cardGesture struct {
	drag   paneDrag
	origin worklayout.Tree
	area   worklayout.Rect
	start  ui.Point
	slots  map[worklayout.PaneID]worklayout.Rect
	inputs map[worklayout.PaneID]ui.Rect
	shown  map[worklayout.PaneID]*ui.Signal[cardPosition]
	lift   cardPosition
	held   bool
	loop   *ui.FrameLoop
}

func (a *App) cardGestureSignal() *ui.Signal[*cardGesture] {
	if a.cardGesture == nil {
		a.cardGesture = ui.NewSignal[*cardGesture](nil)
	}
	return a.cardGesture
}

// Defer a title/status refresh while this header owns pointer capture.
func (a *App) trackCardMetadata(id worklayout.PaneID) {
	if g := a.cardGestureSignal().Get(); g == nil || g.drag.pane != id {
		a.paneSessionUpdates().Get()
	}
}

func (a *App) bindCardDrag(button ui.Element, leaf worklayout.Leaf, title string, activate func(x float32)) {
	state := a.cardGestureSignal()
	var start ui.Point
	var pressed, dragged bool
	pressX := float32(-1)
	var g *cardGesture
	button.KeepFocus().OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			start, pressed, dragged, g = ev.Window, true, false, nil
			pressX = ev.X
			// A second press catches the settling card exactly where the user grabbed it.
			if current := state.Peek(); current != nil && !current.held && a.splitPanesVisible() {
				g = a.liftCard(leaf, title, start)
			}
		case ui.PointerMove:
			if !pressed {
				return
			}
			if !dragged {
				dx, dy := ev.Window.X-start.X, ev.Window.Y-start.Y
				if dx*dx+dy*dy < 16 {
					return
				}
				dragged = true
				if !a.splitPanesVisible() {
					return
				}
				if g == nil {
					g = a.liftCard(leaf, title, start)
				}
			}
			if g != nil && state.Peek() == g && g.held {
				a.trackCard(g, ev.Window)
			}
		case ui.PointerRelease, ui.PointerCancel:
			pressed = false
			if g != nil && state.Peek() == g && g.held {
				if dragged && ev.Kind == ui.PointerRelease {
					a.trackCard(g, ev.Window)
				}
				a.landCard(g, dragged && ev.Kind == ui.PointerRelease)
			}
			g = nil
		}
	}).OnKey(func(ev ui.KeyEvent) bool {
		if ev.Key == ui.KeyEnter || ev.Key == ui.KeySpace {
			dragged, pressX = false, -1
		}
		return false
	}).OnClick(func() {
		if !dragged {
			activate(pressX)
		}
		dragged = false
	})
	ui.OnCleanup(func() {
		if g != nil && g.held && state.Peek() == g {
			a.clearCardGesture()
		}
	})
}

func (a *App) liftCard(leaf worklayout.Leaf, title string, at ui.Point) *cardGesture {
	tree := a.paneRegion().tree
	area := a.conversationArea()
	g := &cardGesture{
		drag:   paneDrag{kind: worklayout.PayloadPaneHeader, pane: leaf.ID, session: a.paneSession(leaf.ID), label: title},
		origin: tree, area: area, start: at, held: true,
		slots:  a.paneDropRects(a.visiblePanes()),
		inputs: make(map[worklayout.PaneID]ui.Rect),
		shown:  make(map[worklayout.PaneID]*ui.Signal[cardPosition]),
	}
	old := a.cardGestureSignal().Peek()
	for id, box := range g.slots {
		r := a.cardPosition(box)
		if old != nil && old.shown[id] != nil {
			r = old.shown[id].Peek()
		}
		g.shown[id] = ui.NewSignal(r)
		if a.paneSession(id) != "" {
			g.inputs[id] = a.paneComposerBounds(id)
		}
	}
	if old != nil && old.loop != nil {
		old.loop.Stop()
	}
	g.lift = g.shown[leaf.ID].Peek()
	a.cardGestureSignal().Set(g)
	a.setPaneDrop(paneDrop{Active: true, Header: true})
	if old != nil {
		a.slideCards(g, tree, paneSlideTime)
	}
	return g
}

// In a row of headers, compare the same grab point in each slot. Using
// the pointer's slot would swap almost immediately to the left but only
// after covering most of the next card to the right.
func (g *cardGesture) nearestHeader(x float64) worklayout.PaneID {
	origin := g.slots[g.drag.pane]
	offset := float64(g.start.X) - origin.X
	target, best := g.drag.pane, math.Inf(1)
	for id, box := range g.slots {
		if box.Y != origin.Y {
			continue
		}
		distance := math.Abs(box.X + min(offset, box.W) - x)
		if distance < best || distance == best && box.X < g.slots[target].X {
			target, best = id, distance
		}
	}
	return target
}

func (a *App) trackCard(g *cardGesture, at ui.Point) {
	r := g.lift
	r.X += float64(at.X - g.start.X)
	r.Y += float64(at.Y - g.start.Y)
	g.shown[g.drag.pane].Set(r)

	var target worklayout.PaneID
	zone := worklayout.ZoneCenter
	ref := false
	p := worklayout.Point{X: float64(at.X), Y: float64(at.Y)}
	for id, slot := range g.slots {
		if !paneDropContains(slot, p, a.shellBand) {
			continue
		}
		if p.Y < slot.Y && slot.Y == g.slots[g.drag.pane].Y {
			id = g.nearestHeader(p.X)
		}
		ref = g.drag.session != "" && composerHit(g.inputs[id], at)
		if id == g.drag.pane && !ref {
			break
		}
		target = id
		if p.Y >= slot.Y && !ref {
			zone = worklayout.DropZone(slot, p)
		}
		break
	}
	last := a.paneDrop()
	if last.Target == target && last.Zone == zone && (last.Intent.Kind == worklayout.IntentReference) == ref {
		return
	}
	drop := paneDrop{Active: true}
	if leaf, ok := leafOf(g.origin, target); ok {
		drag := g.drag
		if ref {
			drag.kind = worklayout.PayloadSession
		}
		drop = a.resolvePaneDrop(drag, leaf, zone)
		drop.Visible = true
	}
	drop.Header = true
	a.setPaneDrop(drop)
	tree := g.origin
	if !drop.Disabled && drop.Layout != nil {
		tree = drop.Layout
	}
	a.slideCards(g, tree, paneSlideTime)
}

func (a *App) landCard(g *cardGesture, commit bool) {
	g.held = false
	drop := a.paneDrop()
	a.clearPaneDrop()
	region := a.paneRegion()
	if region.tree != g.origin || a.conversationArea() != g.area {
		a.clearCardGesture()
		return
	}
	if commit && !drop.Disabled {
		switch {
		case drop.Intent.Kind == worklayout.IntentReference:
			if ref, ok := g.drag.reference(); ok {
				a.insertPaneReference(ui.Current(), drop.Target, ref)
			}
		case drop.Layout != nil:
			g.origin = drop.Layout
			a.commitPaneMove(drop.Layout, drop.Intent.Kind)
		}
	}
	a.slideCards(g, region.tree, paneSnapTime)
}

func (a *App) cancelCardDrag() bool {
	if a.cardGesture == nil {
		return false
	}
	g := a.cardGesture.Peek()
	if g == nil || !g.held {
		return false
	}
	a.landCard(g, false)
	return true
}

func (a *App) clearCardGesture() {
	g := a.cardGestureSignal().Peek()
	if g == nil {
		return
	}
	if g.loop != nil {
		g.loop.Stop()
	}
	a.cardGesture.Set(nil)
	if g.held {
		a.clearPaneDrop()
	}
}

func (a *App) slideCards(g *cardGesture, tree worklayout.Tree, duration time.Duration) {
	if g.loop != nil {
		g.loop.Stop()
		g.loop = nil
	}
	type slide struct {
		id       worklayout.PaneID
		from, to cardPosition
	}
	var moves []slide
	for id, box := range a.paneDropRects(a.paneShownTree(tree)) {
		if g.shown[id] == nil {
			continue
		}
		if g.held && id == g.drag.pane {
			continue
		}
		from, to := g.shown[id].Peek(), a.cardPosition(box)
		if from != to {
			moves = append(moves, slide{id, from, to})
		}
	}
	if a.reduceMotion() || len(moves) == 0 {
		for _, m := range moves {
			g.shown[m.id].Set(m.to)
		}
		if !g.held {
			a.clearCardGesture()
		}
		return
	}
	started := ui.Current().Now()
	g.loop = ui.OnFrame(func(frame ui.Frame) bool {
		if a.cardGesture.Peek() != g {
			return false
		}
		elapsed := frame.Now.Sub(started)
		t := float64(panelEnterEase(min(1, max(0, float32(elapsed)/float32(duration)))))
		for _, m := range moves {
			from, b := m.from, m.to
			g.shown[m.id].Set(cardPosition{
				Rect: worklayout.Rect{
					X: from.X + (b.X-from.X)*t, Y: from.Y + (b.Y-from.Y)*t,
					W: from.W + (b.W-from.W)*t, H: from.H + (b.H-from.H)*t,
				},
				left:  from.left + (b.left-from.left)*float32(t),
				right: from.right + (b.right-from.right)*float32(t),
			})
		}
		if elapsed < duration {
			return true
		}
		g.loop = nil
		if !g.held {
			a.cardGesture.Set(nil)
		}
		return false
	})
}

// LivePose translates the mounted pane without laying its transcript out.
// Keep a rendering layer just for the lift, so WebViews remain live at rest.
func (a *App) cardMotion(box ui.Element, id worklayout.PaneID, rect func() worklayout.Rect) {
	state := a.cardGestureSignal()
	lifted := func() bool { g := state.Get(); return g != nil && g.drag.pane == id }
	box.Style(ui.LivePose(func() s.Transform {
		g := state.Get()
		if g == nil || g.shown[id] == nil {
			return s.Transform{}
		}
		base, shown := rect(), g.shown[id].Get()
		return s.Transform{X: float32(shown.X - base.X), Y: float32(shown.Y - base.Y)}
	}), s.When(lifted, s.ZIndex(2), s.Radius(design.WorkspaceShellRadius),
		s.Background(a.palette.Shell),
		s.Shadow(s.BoxShadow{Y: design.OverlayShadowY, Blur: design.OverlayShadowBlur, Spread: design.OverlayShadowSpread, Color: s.RGBA(0, 0, 0, .2)})))
	ui.Effect(func() {
		if lifted() {
			box.Effect(cardLayer{})
		} else {
			box.Effect(nil)
		}
	})
}

type cardLayer struct{}

func (cardLayer) EffectMargin() ui.Point {
	return ui.Point{X: design.OverlayShadowBlur * 2, Y: design.OverlayShadowBlur * 2}
}
func (cardLayer) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, inset ui.Point) {
	scale := p.Scale()
	w, h := content.Size()
	p.ImageRegion(content, ui.Rect{}, ui.Rect{X: box.X - inset.X/scale, Y: box.Y - inset.Y/scale, W: float32(w) / scale, H: float32(h) / scale})
}
