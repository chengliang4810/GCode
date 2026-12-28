package workbench

import (
	"math"
	"time"

	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type tabTooltipState struct {
	scope     string
	warmUntil time.Time
	owners    []*tabTooltipOwner
	shown     int
	revision  *ui.Signal[uint64]
	activity  struct{ PrimaryDown bool }
}

type tabTooltipOwner struct {
	card        ui.Rect
	phase       tabTooltipPhase
	text        string
	deadline    time.Time
	x, y        float32
	close       bool
	primaryDown bool
	cancel      func()
}

type tabTooltipPhase uint8

const (
	tabTooltipIdle tabTooltipPhase = iota
	tabTooltipWaiting
	tabTooltipVisible
)

const (
	tabTooltipWarm = 400 * time.Millisecond
	tabDetailDelay = 350 * time.Millisecond
	tabCloseDelay  = 500 * time.Millisecond
)

type tabTooltipPass struct {
	visible *tabTooltipOwner
}

type tabTooltipCardKey struct {
	scope string
	owner int
}

func (s *tabTooltipState) reconcile(scope string, count int) {
	if s.revision == nil || s.scope != scope {
		s.reset()
		s.scope = scope
		s.revision = ui.NewSignal(uint64(0))
	}
	count *= 2
	for len(s.owners) > count {
		last := len(s.owners) - 1
		s.owners[last].clear()
		s.owners[last] = nil
		s.owners = s.owners[:last]
	}
	for len(s.owners) < count {
		s.owners = append(s.owners, &tabTooltipOwner{close: len(s.owners)%2 == 1})
	}
}

func (s *tabTooltipState) reset() {
	for _, owner := range s.owners {
		owner.clear()
	}
	s.shown = -1
	s.warmUntil = time.Time{}
	s.owners = nil
	s.revision = nil
	s.activity.PrimaryDown = false
}

func (s *tabTooltipState) input(e ui.InputEvent) {
	switch e.Kind {
	case ui.InputPointerDown:
		if e.Button == 0 {
			s.activity.PrimaryDown = true
		}
	case ui.InputPointerUp:
		s.release(e)
		return
	default:
		return
	}
	s.warmUntil = time.Time{}
	s.dismissVisible(nil)
}

// ObserveTabPointerRelease lets the window clear a captured tab press when
// the pointer is released over another pane.
func (s *State) ObserveTabPointerRelease(e ui.InputEvent) {
	if e.Kind == ui.InputPointerUp {
		s.tabTooltip.release(e)
	}
}

func (s *tabTooltipState) release(e ui.InputEvent) {
	if e.Button == 0 {
		s.activity.PrimaryDown = false
	}
	if !e.Canceled {
		for _, owner := range s.owners {
			owner.primaryDown = false
		}
	}
}

func (s *tabTooltipState) dismissVisible(keep *tabTooltipOwner) {
	changed := false
	for _, owner := range s.owners {
		if owner != keep && owner.phase == tabTooltipVisible {
			owner.clear()
			changed = true
		}
	}
	if changed {
		s.changed()
	}
}

func (s *tabTooltipState) changed() {
	if s.revision != nil {
		s.revision.Update(func(revision uint64) uint64 { return revision + 1 })
	}
}

func (s *tabTooltipState) observe(index int, close bool, detail func() string, anchor, hoverTarget ui.Element, hoverChanged func(bool), onMove func(ui.Point)) func(ui.Point) {
	c := ui.Current()
	index *= 2
	if close {
		index++
	}
	owner := s.owners[index]
	if detail() == "" {
		owner.clear()
	}
	hoverTarget.OnHover(func(in bool) {
		hoverChanged(in)
		if !in {
			if owner.phase == tabTooltipVisible && !s.activity.PrimaryDown {
				s.warmUntil = c.Now().Add(tabTooltipWarm)
			}
			owner.clear()
			s.changed()
		}
	})
	arm := func(point ui.Point) {
		if owner.primaryDown && !s.activity.PrimaryDown {
			owner.primaryDown = false
			owner.clear()
			return
		}
		if owner.phase != tabTooltipIdle || owner.primaryDown || s.activity.PrimaryDown || len(c.KeysDown()) != 0 {
			return
		}
		text := detail()
		if text == "" {
			return
		}
		owner.x, owner.y = point.X, point.Y
		if c.Now().Before(s.warmUntil) || s.visible() != nil {
			owner.phase, owner.text = tabTooltipVisible, text
			s.changed()
			return
		}
		owner.phase, owner.text = tabTooltipWaiting, text
		delay := tabDetailDelay
		if close {
			delay = tabCloseDelay
		}
		owner.deadline = c.Now().Add(delay)
		owner.cancel = c.After(delay, func() {
			owner.cancel = nil
			if owner.primaryDown || len(c.KeysDown()) != 0 {
				owner.clear()
				return
			}
			owner.phase = tabTooltipVisible
			s.changed()
		})
	}
	hoverTarget.OnPointerMove(func(x, y float32) {
		bounds := hoverTarget.Bounds()
		point := ui.Point{X: bounds.X + x, Y: bounds.Y + y}
		// MyGo delivers moves to the innermost listener only.
		if onMove != nil {
			onMove(point)
		}
		arm(point)
	})
	anchor.ObserveInput(func(e ui.InputEvent) {
		if e.Kind == ui.InputPointerDown && e.Button == 0 {
			owner.primaryDown = true
		}
	})
	return arm
}

func (s *tabTooltipOwner) clear() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.phase, s.text, s.card, s.deadline = tabTooltipIdle, "", ui.Rect{}, time.Time{}
}

func (s *tabTooltipState) visible() *tabTooltipOwner {
	for i := len(s.owners) - 1; i >= 0; i-- {
		if s.owners[i].phase == tabTooltipVisible {
			return s.owners[i]
		}
	}
	return nil
}

func tabTooltipLineHeight(size, scale float32) float32 {
	// GPUI TextStyle's phi() and Window.pixel_snap use f32 arithmetic,
	// rounding half a device pixel toward zero before returning to DIPs.
	pixels := size * float32(1.618034) * scale
	return float32(math.Ceil(float64(pixels-.5))) / scale
}

func tabTooltipOffset(pointer, extent, limit float32) float32 {
	if pointer+1+extent <= limit {
		return pointer + 1
	}
	return max(0, pointer-1-extent)
}

func (s *State) renderTabTooltip(pass tabTooltipPass) {
	c := ui.Current()
	owner := pass.visible
	s.tabTooltip.shown = -1
	if owner == nil {
		return
	}
	for index, candidate := range s.tabTooltip.owners {
		if candidate == owner {
			s.tabTooltip.shown = index
			break
		}
	}
	p := s.palette()
	width, size := float32(380), design.TextSize(design.TextCaption)
	if owner.close {
		width = 320
	}
	window := c.Size()
	ui.Overlay(func() {
		scale := ui.NewSignal(float32(1))
		measured := ui.NewSignal(ui.Size{})
		card := ui.Box().Key(tabTooltipCardKey{s.viewKey("tab-tooltip:"), s.tabTooltip.shown}).Role(ui.RoleTooltip).PassThrough(true).
			Style(style.Position(style.Absolute),
				style.Left(func() float32 { return tabTooltipOffset(owner.x, measured.Get().Width, window.Get().Width) }),
				style.Top(func() float32 { return tabTooltipOffset(owner.y, measured.Get().Height, window.Get().Height) }),
				style.MaxWidth(width), style.Padding(6, 9), style.Radius(6), style.BorderWidth(1), style.BorderColor(p.Border),
				style.Background(p.Input.Over(p.Background)), style.TextColor(p.Muted), style.Font(tabTooltipFontFamily()),
				style.FontWeight(400), style.FontSize(size), style.FixedLineHeight(func() float32 { return tabTooltipLineHeight(size, scale.Get()) }))
		features := style.FontFeatures(design.ReferenceFontFeatures())
		if layout := c.ShapeText(owner.text, style.Of(style.Font(tabTooltipFontFamily()), style.FontSize(size), style.FontWeight(400), features), 0); layout.Width > width-20 {
			// An implicit width is constrained by the overlay's window width.
			// The card keeps its wrapping width even when part of it is clipped.
			card.Style(style.Width(width))
		}
		card.Draw(func(p *ui.Painter, bounds ui.Rect) {
			owner.card = bounds
			if actual := p.Scale(); actual != scale.Peek() {
				c.After(0, func() { scale.Set(actual) })
			}
		})
		ui.Watch(card.Size().Get, func(size, _ ui.Size) { measured.Set(size) })
		card.Children(func() {
			ui.Text(owner.text).Style(features, style.Dynamic(func() style.Attr {
				if minWidth := tabTooltipLeafMinWidth(owner.text, size, width-20); minWidth > 0 {
					return style.MinWidth(minWidth)
				}
				return style.Attr{}
			}))
		})
		ui.OnCleanup(func() { owner.card = ui.Rect{} })
	})
}
