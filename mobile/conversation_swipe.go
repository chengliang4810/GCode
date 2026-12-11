package main

import "github.com/egoist/mygo/ui"

func conversationSwipe(pane ui.Element) int {
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	offset := ui.Local(pane, "conversation-swipe", func() ui.Point { return ui.Point{} })
	var step int
	pane.Draggable(offset, ui.DraggableOptions{
		Axis: ui.Horizontal,
		Snap: func(release ui.Point) ui.Point {
			const distance = 64 // DIPs
			switch {
			case release.X >= distance && offset.X >= distance:
				step = -1
			case release.X <= -distance && offset.X <= -distance:
				step = 1
			}
			return ui.Point{}
		},
	})
	// Snap can also run while settling after a system cancellation.
	// TODO(mygo 1.0): DragEnded() is gone: use .OnDragging(func(bool) { … })
	if _, _, released := pane.DragEnded(); !released {
		return 0
	}
	return step
}
