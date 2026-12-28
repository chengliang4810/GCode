package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) instructionsLoading() *ui.Signal[bool] {
	if a.agentsLoading == nil {
		a.agentsLoading = ui.NewSignal(false)
	}
	return a.agentsLoading
}

func (a *App) loadGlobalAgentsDraft() {
	service, ok := a.service.(contracts.GlobalInstructionsService)
	if !ok {
		a.notification(toastError, a.t("Could not save AGENTS.md."))
		return
	}
	loading := a.instructionsLoading()
	if loading.Peek() || a.agentsSaving || (a.agentsLoaded && a.agentsDraft != a.agentsSaved) {
		return
	}
	a.agentsLoaded = false
	loading.Set(true)
	a.backgroundTask(func() func() {
		text, err := service.ReadGlobalInstructions(a.ctx)
		return func() {
			defer loading.Set(false)
			if err != nil {
				a.notification(toastError, err.Error())
				return
			}
			a.agentsDraft, a.agentsSaved = text, text
			a.agentsLoaded = true
		}
	})
}

func (a *App) saveGlobalAgentsDraft() {
	// While a write is in flight even a revert to the last saved value is an edit.
	if a.agentsSaving {
		a.agentsSavePending = true
		return
	}
	if !a.agentsLoaded || a.instructionsLoading().Peek() || a.agentsDraft == a.agentsSaved {
		return
	}
	if len(a.agentsDraft) > contracts.MaxGlobalInstructionsBytes {
		a.notification(toastWarning, a.t("AGENTS.md is too large. The limit is 256 KB."))
		return
	}
	service, ok := a.service.(contracts.GlobalInstructionsService)
	if !ok {
		a.notification(toastError, a.t("Could not save AGENTS.md."))
		return
	}
	expected, text := a.agentsSaved, a.agentsDraft
	a.agentsSaving = true
	done := make(chan string, 1)
	a.agentsSaveDone = done
	a.backgroundTask(func() func() {
		err := service.WriteGlobalInstructions(a.ctx, expected, text)
		if err == nil {
			done <- text
		} else {
			done <- expected
		}
		return func() {
			a.agentsSaveDone = nil
			a.agentsSaving = false
			pending := a.agentsSavePending
			a.agentsSavePending = false
			if err != nil {
				a.notification(toastError, err.Error())
				return
			}
			a.agentsSaved = text
			if pending {
				a.saveGlobalAgentsDraft()
			} else {
				a.notification(toastSuccess, a.t("Saved"))
			}
		}
	})
}

func (a *App) personalizationSettings() {
	ui.Row().Key("agents-actions").Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		sectionTitle(tr("Global instructions"))
	})
	ui.DynamicOn(a.instructionsLoading().Get, func(loading bool) {
		input := designsystem.TextArea(&a.agentsDraft).Element.Key("agents-draft").Style(s.Width(s.Fill), s.Height(360)).Label("AGENTS.md").Disabled(loading || !a.agentsLoaded)
		a.settingsInputCommit(input, a.saveGlobalAgentsDraft)
	})
}
