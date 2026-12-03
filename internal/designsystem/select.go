package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// Select creates a shared selector with a styled trigger.
func Select[T comparable](c *ui.Context, value *T) ui.SelectParts[T] {
	sel := ui.SelectBase(c, value)
	SelectTrigger(c, sel.Trigger)
	return sel
}

// SelectTrigger applies the shared selector trigger appearance.
func SelectTrigger(c *ui.Context, trigger ui.Element) ui.Element {
	s, t := design.Controls(), c.Theme()
	return trigger.MinWidth(s.SelectMinWidth).Height(max(s.InputHeight, design.TextSize(c, s.FontSize)*1.5+s.InputPaddingY*2)).
		FontSize(design.TextSize(c, s.FontSize)).Padding(0, s.InputPaddingX).
		Gap(s.ButtonGap).Radius(s.InputRadius).
		Background(t.Surface).Border(s.BorderWidth, t.Border).AlignItems(ui.Center)
}

// SelectButton creates a button styled as a selector trigger.
func SelectButton(c *ui.Context) ui.Element {
	return SelectTrigger(c, ui.ButtonBase(c))
}

// SelectPopup applies the shared selector popup appearance.
func SelectPopup(c *ui.Context, panel ui.Element) ui.Element {
	s := design.Controls()
	return panel.Padding(s.PopupPadding).Radius(s.PopupRadius).
		Background(c.Theme().Background).Border(s.BorderWidth, c.Theme().Border)
}

// SelectItem applies the shared selector item appearance.
func SelectItem(c *ui.Context, item ui.Element) ui.Element {
	// Item inherits the shared trigger's font; option paddings remain in one
	// definition even for numeric, string and enum selects.
	s := design.Controls()
	item.Padding(s.OptionPaddingY, s.OptionPaddingX).
		Gap(s.ButtonGap).Radius(s.OptionRadius)
	if item.Highlighted() {
		item.Background(c.Theme().SurfaceHover)
	}
	return item
}
