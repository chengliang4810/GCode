package workbench

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type tabTooltipTestWindow struct {
	*ui.Tester
	state *State
}

func newTabTooltipTestWindow(s *State, view func(), width, height int) *tabTooltipTestWindow {
	return &tabTooltipTestWindow{Tester: ui.NewTester(view, float32(width), float32(height)), state: s}
}

func tabTooltipStripTester(s *State, width int, expanded bool) *tabTooltipTestWindow {
	return newTabTooltipTestWindow(s, func() {
		c := ui.Current()
		c.SetTheme(s.palette().UI())
		c.DisableAnimations()
		c.Root().Style(style.Background(style.RGB(70, 80, 90)))
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.TabStrip(func() bool { return expanded }) })
	}, width, 80)
}

func (window *tabTooltipTestWindow) card(close bool) (ui.Rect, bool) {
	for _, owner := range window.state.tabTooltip.owners {
		if owner.close == close && owner.card.W > 0 && owner.card.H > 0 {
			return owner.card, true
		}
	}
	return ui.Rect{}, false
}
