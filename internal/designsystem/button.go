// Package designsystem provides reusable native UI components.
// Visual tokens and theme colors are owned by package design.
package designsystem

import (
	"gcode/internal/design"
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
	captionCloseBackplate = ui.Hex("#E81123")
	captionCloseGlyph     = ui.Hex("#FFFFFF")
)

func buttonHeight(c *ui.Context) float32 {
	s := design.Controls()
	return max(s.ButtonHeight, design.TextSize(c, s.FontSize)*1.5+s.ButtonPaddingY*2)
}

// Button creates a button with a shared appearance. Callers supply content,
// layout, identity and behavior without restyling the returned control.
func Button(c *ui.Context, label string, variant ButtonVariant) ui.Element {
	s, t := design.Controls(), c.Theme()
	b := ui.ButtonBase(c).Height(buttonHeight(c)).
		Padding(s.ButtonPaddingY, s.ButtonPaddingX).
		Radius(s.ButtonRadius).Gap(s.ButtonGap).
		FontSize(design.TextSize(c, s.FontSize)).Label(label).AlignItems(ui.Center).Justify(ui.Center)
	switch variant {
	case ButtonPrimary:
		b.Background(t.Accent).TextColor(t.AccentText)
		if b.Hovered() {
			b.Background(t.AccentHover)
		}
		if b.Pressed() {
			b.Background(t.AccentPressed)
		}
	case ButtonSecondary:
		b.Background(t.SurfaceHover).Border(s.BorderWidth, t.Border)
		if b.Hovered() {
			b.Background(t.SurfacePressed)
		}
	case ButtonDanger:
		b.TextColor(design.ReadableOn(t.Danger, t.Background))
		if b.Hovered() {
			// The hover wash is the theme's own muted danger tone: an alpha
			// overlay on the surface would carry no theme guarantee.
			b.Background(design.SemanticTonesFor(t).DangerMuted.Alpha(.1))
		}
	case ButtonCaptionClose:
		if b.Hovered() {
			b.Background(captionCloseBackplate).TextColor(captionCloseGlyph)
		}
		if b.Pressed() {
			b.Background(captionCloseBackplate.Alpha(.8)).TextColor(captionCloseGlyph.Alpha(.8))
		}
	default:
		if b.Hovered() {
			b.Background(t.SurfaceHover)
		}
		if b.Pressed() {
			b.Background(t.SurfacePressed)
		}
	}
	return b
}

// TextButton creates a shared text-only button. The label remains on the
// native control for accessibility while the single-line text child keeps the
// rendered content consistent with the desktop text-button wrappers.
func TextButton(c *ui.Context, label string, variant ButtonVariant) ui.Element {
	return Button(c, label, variant).Children(func() {
		ui.Text(c, label).SingleLine()
	})
}

// InlineIconButton creates the shared compact icon-button surface. The caller
// supplies the glyph and action while the label also provides its tooltip.
func InlineIconButton(c *ui.Context, label string) ui.Element {
	size := design.Controls().InlineIconButtonSize
	return Button(c, label, ButtonPlain).MinHeight(0).Size(size, size).Padding(0).Tooltip(label)
}
