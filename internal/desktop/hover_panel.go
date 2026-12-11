package desktop

import (
	"time"

	"github.com/egoist/mygo/ui"
)

type hoverPanelState struct {
	open, suppressed, keyboard bool
	leaveAt                    time.Time
}

func (state *hoverPanelState) finish(hovered bool) {
	c := ui.Current()
	if hovered || state.keyboard {
		state.leaveAt = time.Time{}
		return
	}
	state.suppressed = false
	if !state.open {
		return
	}
	if state.leaveAt.IsZero() {
		// Allow the pointer to cross the gap between the trigger and panel.
		state.leaveAt = c.Now().Add(180 * time.Millisecond)
	}
	if delay := state.leaveAt.Sub(c.Now()); delay > 0 {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(delay)
	} else {
		state.open = false
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
}
