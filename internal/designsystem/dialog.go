package designsystem

import (
	"gcode/internal/design"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Modal keeps the backdrop separate so only content behind it blurs.
func Modal(open *ui.Signal[bool], scrim style.Color, content func(backdrop, panel ui.Element)) {
	modal(open, scrim, func(backdrop, panel ui.Element) {
		panel.Style(DialogMotion())
		content(backdrop, panel)
	})
}

// ImagePreview shows the first frame at its original color, even for a short GIF.
func ImagePreview(open *ui.Signal[bool], p design.Tokens, content func(ui.Element)) {
	modal(open, style.RGBA(0, 0, 0, .8), func(_, panel ui.Element) {
		panel.Style(style.Background(p.Background), style.Radius(design.DialogRadius), style.Padding(12))
		content(panel)
	})
}

func modal(open *ui.Signal[bool], scrim style.Color, content func(backdrop, panel ui.Element)) {
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		if !mountedPreferences().ReduceTransparency {
			backdrop.Material(glass.Blur{Radius: design.DialogBlur})
		}
		backdrop.Draw(func(p *ui.Painter, r ui.Rect) { p.Fill(r, scrim, 0) })
		content(backdrop, panel)
	})
}

// DialogFor keeps the current value alive until this panel is dismissed.
// A dismissal from a previous panel cannot close its replacement.
func DialogFor[T comparable](item *ui.Signal[T], palette design.Tokens, content func(T, ui.Element)) {
	size := ui.Current().Size()
	ui.DynamicOn(item.Get, func(value T) {
		var zero T
		if value == zero {
			return
		}
		visible := ui.NewSignal(true)
		ui.Watch(visible.Get, func(open, _ bool) {
			if !open && item.Peek() == value {
				item.Set(zero)
			}
		})
		Dialog(visible, palette, func(panel ui.Element) {
			panel.Style(style.Padding(20), style.Gap(12),
				style.MinWidth(func() float32 { return max(1, min(280, size.Get().Width-32)) }),
				style.MaxWidth(func() float32 { return max(1, min(560, size.Get().Width-32)) }),
				style.MaxHeight(func() float32 { return max(1, size.Get().Height-32) }))
			content(value, panel)
		})
	})
}

// Dialog leaves sizing, actions and focus to its contents.
func Dialog(open *ui.Signal[bool], palette design.Tokens, content func(ui.Element), source ...*ui.Rect) {
	opacity := float32(.32)
	if palette.Dark {
		opacity = .52
	}
	modal(open, style.RGBA(0, 0, 0, opacity), func(_ ui.Element, panel ui.Element) {
		if len(source) == 1 && source[0].W > 0 && source[0].H > 0 && !mountedPreferences().ReduceMotion {
			expandCard(panel, *source[0])
		} else {
			panel.Style(DialogMotion())
		}
		design.OverlayShadow(panel).Style(style.Radius(design.DialogRadius),
			style.Background(palette.Dialog), style.BorderWidth(design.Controls().BorderWidth), style.BorderColor(palette.Border))
		content(panel)
	})
}
