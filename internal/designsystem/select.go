package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Select creates a shared selector with a styled trigger.
func Select[T comparable](value *T) ui.SelectParts[T] {
	sel := ui.SelectBase(value)
	SelectTrigger(sel.Trigger)
	return sel
}

// SelectTrigger applies the shared selector trigger appearance.
func SelectTrigger(trigger ui.Element) ui.Element {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
	return trigger.MinWidth(s.SelectMinWidth).Height(max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)).
		FontSize(design.TextSize(s.FontSize)).Padding(0, s.InputPaddingX).
		Gap(s.ButtonGap).Radius(s.InputRadius).
		Background(style.Palette.Surface).Border(s.BorderWidth, style.Palette.Border).AlignItems(style.Center)
}

// SelectButton creates a button styled as a selector trigger.
func SelectButton() ui.Element {
	return SelectTrigger(ui.ButtonBase())
}

// SelectPopup applies the shared selector popup appearance.
func SelectPopup(panel ui.Element) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	return panel.Padding(s.PopupPadding).Radius(s.PopupRadius).
		Background(style.Palette.Background).Border(s.BorderWidth, style.Palette.Border)
}

// SelectItem applies the shared selector item appearance.
func SelectItem(item ui.Element) ui.Element {
	// Item inherits the shared trigger's font; option paddings remain in one
	// definition even for numeric, string and enum selects.
	s := design.Controls()
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	item.Padding(s.OptionPaddingY, s.OptionPaddingX).
		Gap(s.ButtonGap).Radius(s.OptionRadius)
	// TODO(mygo 1.0): Highlighted is gone: a menu item's .OnHighlight(fn), a combobox's Highlighted()
	if item.Highlighted() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		item.Background(style.Palette.SurfaceHover)
	}
	return item
}
