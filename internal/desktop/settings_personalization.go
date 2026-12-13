package desktop

import (
	"slices"
	"strings"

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
	if loading.Peek() || a.agentsSaving || a.agentsDraft != a.agentsSaved {
		return
	}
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
		}
	})
}

func (a *App) saveGlobalAgentsDraft() {
	// While a write is in flight even a revert to the last saved value is an edit.
	if a.agentsSaving {
		a.agentsSavePending = true
		return
	}
	if a.instructionsLoading().Peek() || a.agentsDraft == a.agentsSaved {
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
	text := a.agentsDraft
	a.agentsSaving = true
	done := make(chan struct{})
	a.agentsSaveDone = done
	a.backgroundTask(func() func() {
		defer close(done)
		err := service.WriteGlobalInstructions(a.ctx, text)
		return func() {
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

func (a *App) memorySettings() {
	p := &a.state.Settings.Personalization
	a.settingsCard(func() {
		a.settingsRow("Auto memory", "Remember facts about you and your projects across sessions. Off until you turn it on.", func() {
			a.settingsToggle("Auto memory", &p.MemoryEnabled)
		})
	})
}

func (a *App) personalizationSettings() {
	ui.Row().Key("agents-actions").Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		sectionTitle(tr("Global instructions"))
	})
	ui.DynamicOn(a.instructionsLoading().Get, func(loading bool) {
		input := designsystem.TextArea(&a.agentsDraft).Element.Key("agents-draft").Style(s.Width(s.Fill), s.Height(360)).Label("AGENTS.md").Disabled(loading)
		a.settingsInputCommit(input, a.saveGlobalAgentsDraft)
	})
	a.pluginInstructionsSettings()
}

func (a *App) pluginInstructionsSettings() {
	const kind = "instructions"
	hasInstructions := func() bool {
		a.transcriptUpdates().Get()
		return slices.ContainsFunc(a.state.Plugins.Installed, func(plugin contracts.InstalledPlugin) bool {
			return plugin.Enabled && slices.ContainsFunc(plugin.ManagedComponents, func(component contracts.PluginComponent) bool {
				return component.Kind == kind
			})
		})
	}
	ui.Show(hasInstructions, func() {
		sectionTitle(tr("Plugin instructions"))
		query := a.capabilityQuery("Global instructions")
		search := ui.NewSignal(*query)
		input := designsystem.TextInputSignal(search).Placeholder(tr("Search")).OnChange(func() { *query = search.Peek() })
		input.Element.Key("resource-search-Global instructions").Style(s.Width(s.Fill)).Label(tr("Search plugin instructions"))
		ui.Dynamic(func() {
			if a.pluginComponentSettings(kind, strings.ToLower(strings.TrimSpace(search.Get()))) == 0 {
				ui.Text(tr("No matching plugin instructions")).Style(s.TextColor(a.palette.Muted))
			}
		})
	})
}
