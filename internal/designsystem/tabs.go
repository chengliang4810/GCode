package designsystem

import (
	"gcode/internal/design"

	"github.com/egoist/mygo/ui"
)

type Tab struct {
	Key, Label string
}

// UnderlineTabs uses native tab semantics and keeps individual automation keys.
func UnderlineTabs(c *ui.Context, selected *int, tabs []Tab) {
	s, theme := design.Controls(), c.Theme()
	parts := ui.TabsBase(c, selected, len(tabs))
	parts.List.Gap(s.ButtonGap).Children(func() {
		for i, item := range tabs {
			c.Key(item.Key)
			tab := parts.Tab(i).Label(item.Label).MinHeight(s.ButtonHeight).
				Padding(s.ButtonPaddingY, s.ButtonPaddingX).TextColor(theme.TextMuted)
			if i == *selected {
				tab.TextColor(theme.Text).FontWeight(600).DrawOver(func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2, W: r.W, H: 2}, theme.Accent, 1)
				})
			} else if tab.Hovered() {
				tab.TextColor(theme.Text)
			}
			tab.Children(func() { ui.Text(c, item.Label).SingleLine() })
		}
	})
}
