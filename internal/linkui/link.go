// Package linkui supplies native, selectable links shared by conversation and
// document views. Owners resolve destinations and perform all navigation.
package linkui

import (
	"strings"
	"time"
	"unicode/utf16"

	"gcode/internal/design"
	"gcode/internal/linktarget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Destination is presentation data resolved by the owner without UI-thread IO.
type Destination struct {
	Raw, Tooltip, Label string
	Kind                linktarget.Kind
	KnownFile, Local    bool
	unresolved          bool
}

// Config keeps opening policy and persistence in the caller.
type Config struct {
	Resolve                    func(raw string) (Destination, bool)
	Open, OpenExternal, Reveal func(raw string)
	OnUnresolved               func(raw string)
	Internal                   bool
	SetInternal                func(bool)
	Selection                  *Selection
}

// ExplicitDestination accepts a written link, including unresolved links when
// the owner provides feedback. Automatic file detection still uses Resolve.
func (cfg Config) ExplicitDestination(raw string) (Destination, bool) {
	if cfg.Resolve != nil {
		if destination, ok := cfg.Resolve(raw); ok {
			if destination.Raw == "" {
				destination.Raw = raw
			}
			return destination, true
		}
	}
	if cfg.OnUnresolved != nil && raw != "" && !strings.HasPrefix(raw, "#") {
		return Destination{Raw: raw, unresolved: true}, true
	}
	return Destination{}, false
}

// OpenLink activates an explicit link rendered by the Markdown view itself.
func (cfg Config) OpenLink(raw string) {
	if destination, ok := cfg.ExplicitDestination(raw); ok {
		open(destination, cfg, false)
	}
}

type stateKey struct{}

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type linkState struct {
	anchor, card     ui.Handle
	wait, leave      time.Time
	shown, dismissed bool
	down, key        uint64
	primary, dragged bool
	pressX, pressY   float32
}

// Link preserves each label span as selectable text. Clicking and keyboard
// activation use native text interaction; dragging a selection is not a click.
func Link(spans []ui.Span, destination Destination, config Config) ui.Element {
	return link(spans, destination, config, true)
}

func link(spans []ui.Span, d Destination, cfg Config, underline bool) ui.Element {
	c := ui.Current()
	spans = append([]ui.Span(nil), spans...)
	var label strings.Builder
	for i := range spans {
		spans[i].Color = s.Palette.Accent
		spans[i].Weight = max(500, spans[i].Weight)
		spans[i].Underline, spans[i].WavyUnderline = false, false
		spans[i].Background, spans[i].Radius = s.Color{}, 0
		label.WriteString(spans[i].Text)
	}
	element := ui.Spans(spans).Role(ui.RoleLink).Focusable().Selectable().
		Style(s.Cursor(s.CursorPointer)).Label(label.String()).Description(targetText(d))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	st := ui.Local(element, stateKey{}, func() linkState { return linkState{} })
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	element.Bind(&st.anchor)
	primary := st.anchor.OwnsPrimaryPress()
	if primary {
		// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
		x, y, _ := c.Root().PointerPosition()
		if !st.primary {
			st.pressX, st.pressY, st.dragged = x, y, false
		} else if dx, dy := x-st.pressX, y-st.pressY; dx*dx+dy*dy >= 16 {
			st.dragged = true
		}
	}
	st.primary = primary
	// TODO(mygo 1.0): c.InputActivity is not in 1.0's *ui.Context
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	keyboard := c.InputActivity().Modality == ui.InputModalityKeyboard
	element.OnClick(func() {
		st.shown, st.dismissed = false, true
		if st.dragged && !keyboard {
			st.dragged = false
			return
		}
		open(d, cfg, false)
	})
	buildMenu := linkMenu(cfg)
	element.ContextMenu(func(menu *ui.Menu) {
		st.shown, st.dismissed = false, true
		buildMenu(menu, d)
	})
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hover := element.Hovered()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if underline && hover {
		// Inline text does not run DrawOver in MyGo. A non-interactive overlay
		// paints its decoration; Block below shapes the whole paragraph so
		// links wrapping after preceding words retain exact line positions.
		bounds := st.anchor.Bounds()
		font := ui.Font{Family: c.Theme().Font, Size: c.Theme().FontSize, Weight: 500}
		drawSpans := append([]ui.Span(nil), spans...)
		color := s.Palette.Accent
		ui.Overlay(func() {
			// TODO(mygo 1.0): .Size(bounds.W) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .AttachAtPoint is not in 1.0: see docs/ui/migration.md
			ui.Box().Style(s.Position(s.Absolute), s.Width(bounds.W), s.Height(bounds.H)).PassThrough(true).AttachAtPoint(bounds.X, bounds.Y, 0).
				Draw(func(p *ui.Painter, _ ui.Rect) {
					drawUnderline(p, bounds, drawSpans, font, 0, 0, utf16Length(label.String()), color)
				})
		})
	}
	tooltip(element, st, targetText(d))
	return element
}

func targetText(d Destination) string {
	if d.Tooltip != "" {
		return d.Tooltip
	}
	return d.Raw
}

func open(d Destination, cfg Config, forceInternal bool) {
	if d.unresolved {
		cfg.OnUnresolved(d.Raw)
		return
	}
	if d.Kind == linktarget.Web && !cfg.Internal && !forceInternal {
		if cfg.OpenExternal != nil {
			cfg.OpenExternal(d.Raw)
		}
		return
	}
	if cfg.Open != nil {
		cfg.Open(d.Raw)
	}
}

func tooltip(anchor ui.Element, st *linkState, text string) {
	c := ui.Current()
	if text == "" {
		return
	}
	now := c.Now()
	// TODO(mygo 1.0): c.InputActivity is not in 1.0's *ui.Context
	activity := c.InputActivity()
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	focused, hovered := anchor.FocusVisible(), anchor.Hovered()
	// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
	x, y, inWindow := c.Root().PointerPosition()
	card := st.card.Bounds()
	overCard := st.shown && inWindow && x >= card.X && y >= card.Y &&
		x < card.X+card.W && y < card.Y+card.H
	if !hovered && !overCard && !focused {
		st.wait = time.Time{}
		if st.shown {
			if st.leave.IsZero() {
				st.leave = now.Add(180 * time.Millisecond)
			}
			if now.Before(st.leave) {
				// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
				c.After(st.leave.Sub(now))
			} else {
				st.shown, st.dismissed = false, false
			}
		} else {
			st.dismissed = false
		}
	} else {
		st.leave = time.Time{}
	}
	if activity.DownSerial != st.down || activity.KeyDownSerial != st.key && !focused {
		st.shown, st.dismissed = false, true
	}
	st.down, st.key = activity.DownSerial, activity.KeyDownSerial
	if !st.dismissed && !activity.PrimaryDown {
		switch {
		case focused:
			st.shown = true
		case hovered:
			if st.wait.IsZero() {
				st.wait = now.Add(600 * time.Millisecond)
			}
			if !now.Before(st.wait) {
				st.shown = true
			} else {
				// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
				c.After(st.wait.Sub(now))
			}
		}
	}
	if !st.shown {
		return
	}
	size := design.TextSize(design.TextSmall)
	lineHeight := size * 1.5
	maxWidth := min(float32(360), max(float32(40), c.Root().Bounds().W-40))
	maxHeight := min(24*lineHeight, max(2*lineHeight, c.Root().Bounds().H-40))
	ui.Overlay(func() {
		// TODO(mygo 1.0): .MaxWidth(maxWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(design.Controls().BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(c.Theme().Surface.Over(c.Theme().Background)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .AttachTo is not in 1.0: see docs/ui/migration.md
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		tip := ui.Box().Bind(&st.card).Style(s.Position(s.Absolute), s.MaxWidth(maxWidth), s.Padding(8, 10), s.Radius(6), s.BorderWidth(design.Controls().BorderWidth), s.BorderColor(s.Palette.
			Border), s.Background(c.Theme().Surface.Over(c.Theme().Background)), s.TextColor(s.Palette.
			TextMuted), s.FontSize(size), s.FixedLineHeight(lineHeight), s.Margin(0, 0, 6, 0)).Role(ui.RoleTooltip).
			Label(text).
			AttachTo(anchor, s.AnchorTop, s.AnchorBottom)
		// TODO(mygo 1.0): this handler changes st.shown, st.dismissed, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		tip.OverlayShortcut(0, ui.KeyEscape, func() {
			st.shown, st.dismissed = false, true
		})
		tip.Children(func() {
			// An interactive card lets the pointer leave the label to scroll
			// the full destination. It never truncates the target string.
			// TODO(mygo 1.0): .MaxHeight(maxHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .MaxWidth(maxWidth - 20) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.MaxHeight(maxHeight), s.MaxWidth(maxWidth-20)).Children(func() {
				ui.Text(text)
			})
		})
	})
}

func utf16Length(text string) int { return len(utf16.Encode([]rune(text))) }

func drawUnderline(p *ui.Painter, bounds ui.Rect, spans []ui.Span, font ui.Font, lineHeight float32, start, end int, color s.Color) {
	// TODO(mygo 1.0): ui.ShapeRichTextWith takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
	layout := ui.ShapeRichTextWith(spans, font, ui.TextShape{Width: bounds.W, FixedLineHeight: lineHeight})
	for _, rect := range layout.SelectionRects(ui.TextInputRange{Start: start, End: end}) {
		y := bounds.Y + rect.Y + rect.H - 2
		for x := bounds.X + rect.X; x < bounds.X+rect.X+rect.W; x += 3 {
			p.Fill(ui.Rect{X: x, Y: y, W: 1, H: 1}, color, .5)
		}
	}
}
