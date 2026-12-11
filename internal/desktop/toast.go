package desktop

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type toastKind uint8

const (
	toastInfo toastKind = iota
	toastSuccess
	toastWarning
	toastError
)

func (a *App) notification(kind toastKind, message string) {
	a.toastKind, a.toast = kind, message
	a.toastUntil = time.Now().Add(3 * time.Second)
}

func (a *App) toastView() {
	c := ui.Current()
	if a.toast == "" || !time.Now().Before(a.toastUntil) {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, _ := c.Size()
	ui.Overlay(func() {
		ui.Row().Style(s.Position(s.Absolute), s.Top(48), s.Left(0), s.Right(0), s.Justify(s.Center)).Children(func() {
			// TODO(mygo 1.0): controlToast no longer takes a context: give the key to the element it makes with .Key
			// TODO(mygo 1.0): .MaxWidth(min(float32(560), max(float32(0), width-32))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			controlToast(a.toastKind, tr(a.toast)).Style(s.MaxWidth(min(float32(560), max(float32(0), width-32))))
		})
	})
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(time.Until(a.toastUntil))
}
