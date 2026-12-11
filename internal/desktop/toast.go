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

const toastLifetime = 3 * time.Second

func (a *App) notification(kind toastKind, message string) {
	a.toastKind, a.toast = kind, message
	a.toastUntil = time.Now().Add(toastLifetime)
	if a.toastUpdates != nil {
		a.toastUpdates.Set(a.toastUpdates.Peek() + 1)
	}
}

func (a *App) toastView() {
	c := ui.Current()
	viewport := c.Size()
	if a.toastUpdates == nil {
		a.toastUpdates = ui.NewSignal(uint64(0))
	}
	ui.Dynamic(func() {
		a.toastUpdates.Get()
		delay := time.Until(a.toastUntil)
		if a.toast == "" || delay <= 0 {
			return
		}
		visible := ui.NewSignal(true)
		cancel := c.After(delay, func() { visible.Set(false) })
		ui.OnCleanup(cancel)
		ui.Show(visible.Get, func() {
			ui.Overlay(func() {
				ui.Row().Style(s.Position(s.Absolute), s.Top(48), s.Left(0), s.Right(0), s.Justify(s.Center)).Children(func() {
					controlToast(a.toastKind, tr(a.toast)).Style(s.MaxWidth(func() float32 {
						return min(560, max(0, viewport.Get().Width-32))
					}))
				})
			})
		})
	})
}
