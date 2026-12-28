// Package linkui supplies native, selectable links shared by conversation and
// document views. Owners resolve destinations and perform all navigation.
package linkui

import (
	"strings"
	"time"

	"gcode/internal/design"
	"gcode/internal/designsystem"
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
	// Keep the authored text and monospace style of paths in table cells.
	PreserveCodePaths          bool
	Resolve                    func(raw string) (Destination, bool)
	Open, OpenExternal, Reveal func(raw string)
	OpenOnHost                 func(raw string)
	OnUnresolved               func(raw string)
	Internal                   func() bool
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

// Link renders a native selectable link with the application's open policy.
func Link(spans []ui.Span, destination Destination, config Config) ui.Element {
	spans = append([]ui.Span(nil), spans...)
	var label strings.Builder
	for i := range spans {
		old := spans[i].Style
		spans[i].Style = s.Of(old, s.TextColor(s.Palette.Accent),
			s.FontWeight(max(500, s.Resolve(old).FontWeight())), s.Background(s.Transparent),
			s.Underline(false), s.WavyUnderline(false))
		label.WriteString(spans[i].Text)
	}
	return BindLink(ui.Spans(spans).Selectable(), label.String(), destination, config)
}

// BindLink applies the same native link behavior to an inline object or text.
func BindLink(element ui.Element, label string, destination Destination, config Config) ui.Element {
	target := targetText(destination)
	element.Role(ui.RoleLink).Focusable().
		Style(s.Cursor(s.CursorPointer), s.Hover(s.DottedUnderline(true))).
		Label(label)
	dismiss := func() {}
	if destination.Kind == linktarget.File {
		// Native rich-text links expose their tooltip as the accessible description.
		element.Tooltip(target)
	} else {
		element.Description(target)
		dismiss = linkPreview(element, target)
	}
	var origin ui.Point
	var pressing, dragged, external bool
	element.OnPointer(func(event ui.PointerEvent) {
		if event.Button != 0 {
			return
		}
		switch event.Kind {
		case ui.PointerPress:
			origin, pressing, dragged = event.Window, true, false
			external = event.Mods&ui.Cmd != 0
			dismiss()
		case ui.PointerMove:
			if pressing {
				dx, dy := event.Window.X-origin.X, event.Window.Y-origin.Y
				dragged = dragged || dx*dx+dy*dy >= 16
			}
		case ui.PointerRelease, ui.PointerCancel:
			pressing = false
		}
	})
	element.OnKey(func(event ui.KeyEvent) bool {
		if event.Key == ui.KeySpace {
			return true
		}
		if event.Key == ui.KeyEnter {
			dragged = false
			external = event.Mods&ui.Cmd != 0
		}
		return false
	})
	element.OnClick(func() {
		dismiss()
		useExternal := external
		external = false
		if dragged {
			return
		}
		if useExternal && destination.Kind == linktarget.Web && config.OpenExternal != nil {
			config.OpenExternal(destination.Raw)
			return
		}
		open(destination, config, false)
	})
	buildMenu := linkMenu(config)
	element.ContextMenu(func(menu *ui.Menu) {
		designsystem.Menu(menu)
		dismiss()
		buildMenu(menu, destination)
	})
	return element
}

func linkPreview(anchor ui.Element, text string) func() {
	if text == "" {
		return func() {}
	}
	c := ui.Current()
	shown := ui.NewSignal(false)
	ui.PreviewCardBase(anchor, func(panel ui.Element) {
		panel.Role(ui.RoleTooltip).Label(text).Style(
			s.MaxWidth(func() float32 { return min(360, max(40, c.Size().Get().Width-40)) }),
			s.Padding(8, 10), s.Radius(6), s.BorderWidth(design.Controls().BorderWidth),
			s.BorderColor(s.Palette.Border), s.TextColor(s.Palette.TextMuted),
			s.Background(func() s.Color { t := c.Theme(); return t.Surface.Over(t.Background) }),
			s.FontSize(func() float32 { return design.TextSize(design.TextSmall) }),
		).Children(func() {
			ui.ScrollView().Style(s.MaxHeight(func() float32 {
				return min(design.TextSize(design.TextSmall)*36, max(40, c.Size().Get().Height-40))
			})).Children(func() { ui.Text(text) })
		})
	}, ui.PreviewCardOptions{
		Placement:  ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 6},
		CloseDelay: 180 * time.Millisecond,
		Open:       shown,
	})
	return func() { shown.Set(false) }
}

func targetText(d Destination) string {
	if d.Tooltip != "" {
		return d.Tooltip
	}
	return d.Raw
}

func (cfg Config) internal() bool { return cfg.Internal != nil && cfg.Internal() }

func open(d Destination, cfg Config, forceInternal bool) {
	if d.unresolved {
		cfg.OnUnresolved(d.Raw)
		return
	}
	if d.Kind == linktarget.Web && !cfg.internal() && !forceInternal {
		if cfg.OpenExternal != nil {
			cfg.OpenExternal(d.Raw)
		}
		return
	}
	if cfg.Open != nil {
		cfg.Open(d.Raw)
	}
}
