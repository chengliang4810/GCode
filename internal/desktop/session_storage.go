package desktop

import (
	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

type sessionStorageNoticeState struct {
	active bool
	open   bool
}

func (a *App) sessionStorageNotice(c *ui.Context, session contracts.Session) {
	key := "session-storage-error:" + session.ID
	anchor := ui.Box(c.Key(key)).Absolute().Top(0).Left(0)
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
			textButton(c.Key("reopen"), tr(c, title)).OnClick(func() { state.open = true })
		})
	}
	a.settingsDialogWithFooter(c, key+":dialog", title, &state.open, 520, func() {
		ui.Text(c, session.StorageError).FillWidth().Wrap().Selectable()
		ui.Text(c, tr(c, "Restore access to the original data directory, then retry.")).FillWidth().Wrap()
	}, func() {
		textButton(c.Key("retry"), tr(c, "Retry loading conversation")).OnClick(func() {
			a.dispatch(contracts.Command{Kind: "session.storage.retry", SessionID: session.ID})
		})
	})
}
