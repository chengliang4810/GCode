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
	ButtonFloating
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
	tokens := design.Controls()
	button := ui.ButtonBase().Style(
		style.Height(buttonHeight),
		style.Padding(tokens.ButtonPaddingY, tokens.ButtonPaddingX),
		style.Radius(tokens.ButtonRadius),
		style.Gap(tokens.ButtonGap),
		style.FontSize(func() float32 { return design.TextSize(tokens.FontSize) }),
		style.Align(style.Center),
		style.Justify(style.Center),
	).Label(label)
	if variant != ButtonCaptionClose {
		button.Style(ControlFeedback())
	}
	switch variant {
	case ButtonPrimary:
		return button.Style(
			style.Background(style.Palette.Accent),
			style.TextColor(style.Palette.AccentText),
			style.Hover(style.Background(style.Palette.AccentHover)),
			style.Pressed(style.Background(style.Palette.AccentPressed)),
		)
	case ButtonSecondary:
		return button.Style(
			style.Background(style.Palette.SurfaceHover),
			style.BorderWidth(tokens.BorderWidth),
			style.BorderColor(style.Palette.Border),
			style.Hover(style.Background(style.Palette.SurfacePressed)),
		)
	case ButtonFloating:
		return design.OverlayShadow(button.Style(
			style.Radius(tokens.IconButtonSize/2),
			style.Background(style.Palette.Surface),
			style.BorderWidth(tokens.BorderWidth), style.BorderColor(style.Palette.Border),
			style.Hover(style.Background(style.Palette.SurfaceHover)),
			style.Pressed(style.Background(style.Palette.SurfacePressed)),
		))
	case ButtonDanger:
		return button.Style(style.Dynamic(func() style.Attr {
			theme := c.Theme()
			return style.Of(
				style.TextColor(design.ReadableOn(theme.Danger, theme.Background)),
				style.Hover(style.Background(design.SemanticTonesFor(theme).DangerMuted.Alpha(.1))),
				style.Pressed(style.Background(design.SemanticTonesFor(theme).DangerMuted.Alpha(.18))),
			)
		}))
	case ButtonCaptionClose:
		return button.Style(
			style.Hover(style.Background(captionCloseBackplate), style.TextColor(captionCloseGlyph)),
			style.Pressed(style.Background(captionCloseBackplate.Alpha(.8)), style.TextColor(captionCloseGlyph.Alpha(.8))),
		)
	default:
		return button.Style(
			style.Hover(style.Background(style.Palette.SurfaceHover)),
			style.Pressed(style.Background(style.Palette.SurfacePressed)),
		)
	}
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
	return Button(label, ButtonPlain).Style(style.MinHeight(0), style.Width(size), style.Height(size), style.Padding(0)).Tooltip(label)
}
