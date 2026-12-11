package desktop

import (
	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) sessionStorageNotice(session contracts.Session) {
	if session.StorageError == "" {
		return
	}
	key := "session-storage-error:" + session.ID
	visible := ui.NewSignal(true)
	const title = "Conversation data is unavailable"
	ui.Box().Key(key).Style(s.Position(s.Absolute), s.Top(0), s.Left(0)).Children(func() {
		ui.Show(func() bool { return !visible.Get() }, func() {
			textButton(tr(title)).OnClick(func() { visible.Set(true) })
		})
	})
	a.drawSettingsDialogSignal(key+":dialog", title, visible, 520, false, "", func() {
		ui.Text(session.StorageError).Style(s.Width(s.Fill)).Selectable()
		ui.Text(tr("Restore access to the original data directory, then retry.")).Style(s.Width(s.Fill))
	}, func() {
		textButton(tr("Retry loading conversation")).OnClick(func() {
			a.dispatch(contracts.Command{Kind: "session.storage.retry", SessionID: session.ID})
		})
	})
}
