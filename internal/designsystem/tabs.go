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
	index := ui.NewSignal(*selected)
	UnderlineTabsSignal(index, tabs).OnChange(func() { *selected = index.Peek() })
}

// UnderlineTabsSignal binds the shared tabs directly to selection state.
func UnderlineTabsSignal(index *ui.Signal[int], tabs []Tab) ui.Element {
	tokens := design.Controls()
	parts := ui.TabsBase(index)
	return parts.List.Style(style.Gap(tokens.ButtonGap)).Children(func() {
		for i, item := range tabs {
			tab := parts.Tab().Key(item.Key).Label(item.Label).Style(
				ControlFeedback(), style.MinHeight(tokens.ButtonHeight), style.Padding(tokens.ButtonPaddingY, tokens.ButtonPaddingX),
				style.TextColor(style.Palette.TextMuted), style.Hover(style.TextColor(style.Palette.Text)),
				style.FontWeight(500), style.Checked(style.TextColor(style.Palette.Text)),
			)
			tab.Children(func() {
				TabMark(index, i, func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2, W: r.W, H: 2}, style.Palette.Accent, 1)
				})
				ui.Text(item.Label).Style(style.SingleLine(true))
			})
		}
	})
}
