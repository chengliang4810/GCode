package desktop

import (
	"time"

	"github.com/egoist/mygo/ui"
)

type hoverPanelState struct {
	open, keyboard bool
}

// bindHoverPanel keeps the popup open as the pointer crosses the gap. A
// keyboard opening stays open until the native popup dismisses it.
func bindHoverPanel(trigger ui.Element, visible *ui.Signal[bool], state *hoverPanelState, onOpen func()) func(ui.Element) {
	c := ui.Current()
	var triggerHovered, panelHovered, suppressed bool
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ui.OnCleanup(stop)
	reconcile := func() {
		stop()
		if !triggerHovered && !panelHovered && visible.Peek() && !state.keyboard {
			cancel = c.After(180*time.Millisecond, func() { visible.Set(false) })
		}
	}
	open := func(keyboard bool) {
		onOpen()
		state.keyboard = keyboard
		visible.Set(true)
		reconcile()
	}
	ui.Watch(visible.Get, func(show, _ bool) {
		state.open = show
		if !show {
			stop()
			panelHovered = false
			suppressed = triggerHovered
			state.keyboard = false
		}
	})
	trigger.OnHover(func(hovered bool) {
		triggerHovered = hovered
		if !hovered {
			suppressed = false
		} else if !suppressed && !visible.Peek() {
			open(false)
		}
		reconcile()
	}).OnClick(func() {
		suppressed = false
		open(!triggerHovered)
	})
	return func(panel ui.Element) {
		panel.OnHover(func(hovered bool) {
			panelHovered = hovered
			reconcile()
		})
	}
}
