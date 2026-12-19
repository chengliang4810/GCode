package desktop

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type integrationUIState struct {
	RenameOpen           bool
	renameVisible        *ui.Signal[bool]
	pageRevision         *ui.Signal[uint64]
	RenameID, RenameText string
}

func (s *integrationUIState) pageUpdates() *ui.Signal[uint64] {
	if s.pageRevision == nil {
		s.pageRevision = ui.NewSignal(uint64(0))
	}
	return s.pageRevision
}

func (s *integrationUIState) refreshPage() {
	if s.pageRevision != nil {
		s.pageRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (s *integrationUIState) renameVisibility() *ui.Signal[bool] {
	if s.renameVisible == nil {
		s.renameVisible = ui.NewSignal(s.RenameOpen)
	}
	return s.renameVisible
}

func (s *integrationUIState) showRename(open bool) {
	s.RenameOpen = open
	s.renameVisibility().Set(open)
}

func (a *App) integrationDialogs() {
	s := &a.integrationUI
	rename := s.renameVisibility()
	ui.Watch(rename.Get, func(open, _ bool) { s.RenameOpen = open })
	var name *ui.Signal[string]
	a.drawSettingsDialogSignal("rename-device-dialog", "Rename device", rename, 360, false, "", func() {
		name = ui.NewSignal(s.RenameText)
		input := designsystem.TextInputSignal(name).Placeholder(tr("Device name")).OnChange(func() { s.RenameText = name.Peek() }).
			OnSubmit(a.renameDevice)
		input.Element.Label(tr("Device name")).AutoFocus()
	}, func() {
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			textButton(tr("Cancel")).OnClick(func() { s.showRename(false) })
			textButton(tr("Rename")).Disabled(func() bool { return strings.TrimSpace(name.Get()) == "" }).OnClick(a.renameDevice)
		})
	})
}

func (a *App) renameDevice() {
	s := &a.integrationUI
	if strings.TrimSpace(s.RenameText) == "" {
		return
	}
	a.dispatch(contracts.Command{Kind: "device.rename", ID: s.RenameID, Name: s.RenameText})
}

func (a *App) integrationCommandFinished(cmd contracts.Command, err error) bool {
	if cmd.Kind != "device.rename" || err != nil {
		return false
	}
	a.integrationUI.showRename(false)
	a.integrationUI.refreshPage()
	return true
}

func (a *App) integrationHasSurface() bool { return a.integrationUI.RenameOpen }
