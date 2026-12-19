package desktop

import (
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

func (a *App) diagnosticsExportButton() {
	service, ok := a.service.(contracts.DiagnosticsService)
	busy := ui.NewSignal(false)
	title := a.t("Export diagnostics")
	textButton(title).Key("settings-export-diagnostics").Disabled(func() bool { return !ok || busy.Get() }).OnClick(func() {
		if busy.Peek() || a.win == nil {
			return
		}
		busy.Set(true)
		window, ctx := a.win, a.ctx
		a.backgroundTask(func() func() {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, Title: title, DefaultPath: "GCode-diagnostics.zip", Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}}})
			if err == nil && path != "" {
				var data []byte
				data, err = service.ExportDiagnostics(ctx)
				if err == nil {
					err = os.WriteFile(path, data, 0600)
				}
			}
			return func() {
				busy.Set(false)
				if err != nil {
					a.notification(toastError, err.Error())
				} else if path != "" {
					a.notification(toastSuccess, a.t("Diagnostics exported"))
				}
			}
		})
	})
}
