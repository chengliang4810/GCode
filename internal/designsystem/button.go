// Package designsystem provides reusable native UI components.
// Visual tokens and theme colors are owned by package design.
package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ButtonVariant selects a shared button appearance.
type ButtonVariant uint8

const (
	ButtonPlain ButtonVariant = iota
	ButtonSecondary
	ButtonPrimary
	ButtonDanger
	// ButtonCaptionClose is the title bar's close control: the system's
	// close-button treatment rather than a theme accent.
	ButtonCaptionClose
)

// Windows caption controls use the system's close colors: a red backplate
// with a white glyph while hovered or pressed.
var (
	captionCloseBackplate = style.Hex("#E81123")
	captionCloseGlyph     = style.Hex("#FFFFFF")
)

func buttonHeight() float32 {
	s := design.Controls()
	return max(s.ButtonHeight, design.TextSize(s.FontSize)*1.5+s.ButtonPaddingY*2)
}

// Button creates a button with a shared appearance. Callers supply content,
// layout, identity and behavior without restyling the returned control.
func Button(label string, variant ButtonVariant) ui.Element {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	// TODO(mygo 1.0): .Height(buttonHeight()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.ButtonPaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .FontSize(design.TextSize(s.FontSize)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Style(style.Height(buttonHeight()), style.Padding(s.ButtonPaddingY, s.ButtonPaddingX), style.Radius(s.ButtonRadius), style.Gap(s.ButtonGap), style.FontSize(design.TextSize(s.FontSize)), style.Align(style.Center), style.Justify(style.Center)).Label(label)
	switch variant {
	case ButtonPrimary:
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.Accent).TextColor(style.Palette.AccentText)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if b.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(style.Palette.AccentHover)
		}
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if b.Pressed() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(style.Palette.AccentPressed)
		}
	case ButtonSecondary:
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfaceHover).Border(s.BorderWidth, style.Palette.Border)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if b.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(style.Palette.SurfacePressed)
		}
	case ButtonDanger:
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		b.TextColor(design.ReadableOn(style.Palette.Danger, style.Palette.Background))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if b.Hovered() {
			// The hover wash is the theme's own muted danger tone: an alpha
			// overlay on the surface would carry no theme guarantee.
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(design.SemanticTonesFor(t).DangerMuted.Alpha(.1))
		}
	case ButtonCaptionClose:
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if b.Hovered() {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(captionCloseBackplate).TextColor(captionCloseGlyph)
		}
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if b.Pressed() {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(captionCloseBackplate.Alpha(.8)).TextColor(captionCloseGlyph.Alpha(.8))
		}
	default:
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if b.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(style.Palette.SurfaceHover)
		}
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if b.Pressed() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(style.Palette.SurfacePressed)
		}
	}
	return b
}

// TextButton creates a shared text-only button. The label remains on the
// native control for accessibility while the single-line text child keeps the
// rendered content consistent with the desktop text-button wrappers.
func TextButton(label string, variant ButtonVariant) ui.Element {
	return Button(label, variant).Children(func() {
		ui.Text(label).Style(style.SingleLine(true))
	})
}

// InlineIconButton creates the shared compact icon-button surface. The caller
// supplies the glyph and action while the label also provides its tooltip.
func InlineIconButton(label string) ui.Element {
	size := design.Controls().InlineIconButtonSize
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return Button(label, ButtonPlain).Style(style.MinHeight(0), style.Width(size), style.Height(size), style.Padding(0)).Tooltip(label)
}
