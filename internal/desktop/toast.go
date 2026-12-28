package desktop

import (
	"slices"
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

type toastNotice struct {
	kind    toastKind
	message string
	until   time.Time
}

func (a *App) toastStack() *ui.Signal[[]*toastNotice] {
	if a.toasts == nil {
		a.toasts = ui.NewSignalFunc([]*toastNotice(nil), slices.Equal)
	}
	return a.toasts
}

func (a *App) notification(kind toastKind, message string) {
	if message == "" {
		return
	}
	now := time.Now()
	items := []*toastNotice{{kind, message, now.Add(toastLifetime)}}
	stack := a.toastStack()
	for _, old := range stack.Peek() {
		if old.until.After(now) && (old.kind != kind || old.message != message) {
			items = append(items, old)
			if len(items) == 3 {
				break
			}
		}
	}
	stack.Set(items)
}

func (a *App) copyAndNotify(text, message string) {
	ui.Current().WriteClipboardThen(text, func(err error) {
		if err != nil {
			a.notification(toastError, "Copy failed. Try again.")
			return
		}
		a.notification(toastSuccess, message)
	})
}

func (a *App) toastView() {
	c := ui.Current()
	viewport := c.Size()
	stack := a.toastStack()
	ui.Overlay(func() {
		ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(48), s.Left(0), s.Right(0),
			s.Align(s.Center), s.Gap(6), s.Overflow(s.Clip),
			s.MaxHeight(func() float32 { return max(0, viewport.Get().Height-64) })).Children(func() {
			ui.For(stack.Get, func(item *toastNotice) *toastNotice { return item }, func(item *toastNotice) {
				ui.OnCleanup(c.After(max(0, time.Until(item.until)), func() {
					stack.Update(func(active []*toastNotice) []*toastNotice {
						return slices.DeleteFunc(slices.Clone(active), func(v *toastNotice) bool { return v == item })
					})
				}))
				controlToast(item.kind, tr(item.message)).PassThrough(true).Style(s.NoShrink(true),
					s.MaxWidth(func() float32 { return min(560, max(0, viewport.Get().Width-32)) }))
			})
		})
	})
}
