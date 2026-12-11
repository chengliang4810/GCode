package designsystem

import (
	"gcode/internal/design"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type Tab struct {
	Key, Label string
}

// UnderlineTabs uses native tab semantics and keeps individual automation keys.
func UnderlineTabs(selected *int, tabs []Tab) {
	c := ui.Current()
	s, theme := design.Controls(), c.Theme()
	parts := ui.TabsBase(selected)
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	parts.List.Gap(s.ButtonGap).Children(func() {
		for i, item := range tabs {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(item.Key)
			// TODO(mygo 1.0): .Tab() takes no index in 1.0: the first call makes tab 0, the next tab 1, so call it in their order (it was i)
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
			tab := parts.Tab().Label(item.Label).MinHeight(s.ButtonHeight).
				Padding(s.ButtonPaddingY, s.ButtonPaddingX).TextColor(style.Palette.TextMuted)
			if i == *selected {
				tab.TextColor(style.Palette.Text).FontWeight(600).DrawOver(func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2, W: r.W, H: 2}, style.Palette.Accent, 1)
				})
			} else if tab.Hovered() {
				tab.TextColor(style.Palette.Text)
			}
			tab.Children(func() { ui.Text(item.Label).Style(style.SingleLine(true)) })
		}
	})
}
