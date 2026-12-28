package designsystem

import (
	"time"

	"gcode/internal/design"
	localize "gcode/internal/i18n/view"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	DeleteHold  = 2 * time.Second
	deleteReset = 200 * time.Millisecond
)

// HoldDelete requires one uninterrupted press. The deadline, not the last
// painted frame, authorizes the action, including with reduced motion.
func HoldDelete(label string, disabled func() bool, submit func()) ui.Element {
	c := ui.Current()
	hint := localize.T("Hold 2s to delete")
	button := TextButton(hint, ButtonDanger).Label(label).Description(hint)
	progress := ui.NewAnimated(0, ui.Animation{Duration: DeleteHold, Ease: ui.Linear, NonMotion: true})
	var cancel func()
	reset := func() {
		if cancel != nil {
			cancel()
			cancel = nil
			progress.Animate(0, ui.Animation{Duration: deleteReset, Ease: ui.EaseOut})
		}
	}
	press := func(down bool) {
		if !down {
			reset()
			return
		}
		if cancel != nil || disabled != nil && disabled() {
			return
		}
		progress.Jump(0)
		progress.Set(1)
		cancel = c.After(DeleteHold, func() {
			cancel = nil
			progress.Jump(0)
			if disabled == nil || !disabled() {
				submit()
			}
		})
	}
	// The window clears held keys on blur even when the focused element
	// stays the same and the key-up goes to another window.
	ui.Watch(func() bool { return c.KeyDown(ui.KeyEnter) }, func(down, was bool) {
		if was && !down {
			reset()
		}
	})
	if disabled != nil {
		button.Disabled(disabled)
		ui.Watch(disabled, func(off, _ bool) {
			if off {
				reset()
			}
		})
	}
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	button.OnPress(press).OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerCancel || e.Kind == ui.PointerMove && !button.Bounds().Contains(e.Window) {
			reset()
		}
	}).OnFocus(func(focused bool) {
		if !focused {
			reset()
		}
	}).OnKey(func(e ui.KeyEvent) bool {
		if e.Key != ui.KeyEnter || e.Mods != 0 {
			return false
		}
		if !e.Repeat {
			press(true)
		}
		return true
	}).OnKeyUp(func(e ui.KeyEvent) bool {
		if e.Key != ui.KeyEnter {
			return false
		}
		reset()
		return true
	}).OnClick(func() { c.Announce(hint) })
	ui.Effect(func() { progress.Get(); button.Repaint() })
	return button.Draw(func(p *ui.Painter, r ui.Rect) {
		if fraction := progress.Peek(); fraction > 0 {
			p.Clip(r, design.Controls().ButtonRadius, func() {
				r.W *= fraction
				p.Fill(r, s.Palette.Danger.Alpha(.24), 0)
			})
		}
	})
}
