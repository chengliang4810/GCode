package desktop

import "gcode/internal/contracts"

func (a *App) stopRun() {
	if a.paletteVisibility().Peek() || a.modelMenuOpen() || a.effortMenuOpen() || a.projectMenuSignal().Get() || a.deviceMenuSignal().Peek() || a.viewMenu || a.branchMenu || a.imageOpen || a.renameOpen || a.projectDialogSignal().Peek() || a.attachmentOpen || a.background.adjusting() || a.errorText != "" || a.integrationHasSurface() {
		return
	}
	status := a.currentSession().Status
	if status == contracts.Working || status == contracts.AwaitingInput {
		a.dispatch(contracts.Command{Kind: "message.stop", SessionID: a.sessionID})
	}
}
