package main

import "github.com/egoist/mygo/ui"

func conversationSwipe(pane ui.Element) int {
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
	if _, _, released := pane.DragEnded(); !released {
		return 0
	}
	return step
}
