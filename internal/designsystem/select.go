package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Select creates a shared selector with a styled trigger.
func Select[T comparable](value *T) *ui.SelectParts[T] {
	selected := ui.NewSignal(*value)
	parts := SelectSignal(selected)
	parts.Trigger.OnChange(func() { *value = selected.Peek() })
	return parts
}

// SelectSignal creates a shared selector backed by a reactive value.
func SelectSignal[T comparable](selected *ui.Signal[T]) *ui.SelectParts[T] {
	parts := ui.SelectBase(selected)
	SelectTrigger(parts.Trigger)
	return parts
}

// SelectTrigger applies the shared selector trigger appearance.
func SelectTrigger(trigger ui.Element) ui.Element {
	tokens := design.Controls()
	return trigger.Style(
		style.MinWidth(tokens.SelectMinWidth),
		style.Height(func() float32 {
			return max(tokens.InputHeight, design.TextSize(tokens.FontSize)*1.5+tokens.InputPaddingY*2)
		}),
		style.FontSize(func() float32 { return design.TextSize(tokens.FontSize) }),
		style.Padding(0, tokens.InputPaddingX), style.Gap(tokens.ButtonGap), fieldStyle(tokens),
		style.Pressed(style.Background(style.Palette.SurfaceHover)), style.Align(style.Center),
	)
}

// SelectButton creates a button styled as a selector trigger.
func SelectButton() ui.Element {
	return SelectTrigger(ui.ButtonBase())
}

// SelectPopup applies the shared selector popup appearance.
func SelectPopup(panel, trigger ui.Element) ui.Element {
	PopupMotion(panel, trigger)
	tokens := design.Controls()
	return design.OverlayShadow(panel).Style(style.Padding(tokens.PopupPadding), style.Radius(tokens.PopupRadius),
		style.Background(style.Palette.Background), style.BorderWidth(tokens.BorderWidth), style.BorderColor(style.Palette.Border))
}

// SelectItem applies the shared selector item appearance.
func SelectItem(item ui.Element) ui.Element {
	tokens := design.Controls()
	highlight := style.Background(style.Palette.SurfaceHover)
	return item.Style(ControlFeedback(), style.Padding(tokens.OptionPaddingY, tokens.OptionPaddingX),
		style.Gap(tokens.ButtonGap), style.Radius(tokens.OptionRadius), style.Focused(highlight), style.Hover(highlight),
		style.Pressed(style.Background(style.Palette.SurfacePressed)))
}
