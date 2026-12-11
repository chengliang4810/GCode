package desktop

import (
	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type sessionStorageNoticeState struct {
	active bool
	open   bool
}

func (a *App) sessionStorageNotice(session contracts.Session) {
	key := "session-storage-error:" + session.ID
	anchor := ui.Box().Key(key).Style(s.Position(s.Absolute), s.Top(0), s.Left(0))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	state := ui.Local(anchor, "notice", func() sessionStorageNoticeState { return sessionStorageNoticeState{} })
	if session.StorageError == "" {
		*state = sessionStorageNoticeState{}
		return
	}
	if !state.active {
		state.active, state.open = true, true
	}
	const title = "Conversation data is unavailable"
	if !state.open {
		anchor.Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr(title)).OnClick(func() { state.open = true })
		})
	}
	a.settingsDialogWithFooter(key+":dialog", title, &state.open, 520, func() {
		ui.Text(session.StorageError).Style(s.Width(s.Fill)).Selectable()
		ui.Text(tr("Restore access to the original data directory, then retry.")).Style(s.Width(s.Fill))
	}, func() {
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Retry loading conversation")).OnClick(func() {
			a.dispatch(contracts.Command{Kind: "session.storage.retry", SessionID: session.ID})
		})
	})
}
