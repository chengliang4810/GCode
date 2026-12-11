package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func conversationSwipe(pane ui.Element, navigate func(int)) {
	offset := ui.NewSignal(ui.Point{})
	var step int
	pane.Draggable(offset, ui.DraggableOptions{
		Axis: s.Horizontal,
		Snap: func(release ui.Point) ui.Point {
			const distance = 64 // DIPs
			switch {
			case release.X >= distance && offset.Peek().X >= distance:
				step = -1
			case release.X <= -distance && offset.Peek().X <= -distance:
				step = 1
			}
			return ui.Point{}
		},
		OnDragEnd: func(ui.Point) {
			if step != 0 {
				direction := step
				step = 0
				navigate(direction)
			}
		},
	})
}
