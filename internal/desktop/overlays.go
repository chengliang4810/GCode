package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) setError(message string) {
	a.errorText = message
	if a.errorMessage != nil {
		a.errorMessage.Set(message)
	}
}

func (a *App) overlays() {
	a.newProjectDialog()
	a.commandPalette()
	if a.errorMessage == nil {
		a.errorMessage = ui.NewSignal(a.errorText)
	}
	ui.DynamicOn(a.errorMessage.Get, func(message string) {
		if message == "" {
			return
		}
		open := ui.NewSignal(true)
		ui.Watch(open.Get, func(shown, _ bool) {
			if !shown && a.errorText == message {
				a.setError("")
			}
		})
		a.drawSettingsDialogSignal("app-error-dialog", "Unable to complete the operation", open, 440, false, "", func() {
			ui.Text(message).Selectable().Style(s.TextColor(a.palette.Muted))
			textButton(tr("Dismiss")).OnClick(func() { open.Set(false) })
		}, nil)
	})
}
