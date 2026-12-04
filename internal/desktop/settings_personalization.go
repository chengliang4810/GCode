package desktop

import (
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

func (a *App) loadGlobalAgentsDraft() {
	service, ok := a.service.(contracts.GlobalInstructionsService)
	if !ok {
		a.notification(toastError, a.t("Could not save AGENTS.md."))
		return
	}
	if a.agentsLoading || a.agentsSaving || a.agentsDraft != a.agentsSaved {
		return
	}
	a.agentsLoading = true
	a.backgroundTask(func() func() {
		text, err := service.ReadGlobalInstructions(a.ctx)
		return func() {
			a.agentsLoading = false
			if err != nil {
				a.notification(toastError, err.Error())
				return
			}
			a.agentsDraft, a.agentsSaved = text, text
		}
	})
}

func (a *App) saveGlobalAgentsDraft() {
	if a.agentsLoading || a.agentsDraft == a.agentsSaved {
		return
	}
	if len(a.agentsDraft) > contracts.MaxGlobalInstructionsBytes {
		a.notification(toastWarning, a.t("AGENTS.md is too large. The limit is 256 KB."))
		return
	}
	if a.agentsSaving {
		a.agentsSavePending = true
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

func (a *App) memorySettings(c *ui.Context) {
	p := &a.state.Settings.Personalization
	a.settingsCard(c, func() {
		a.settingsRow(c, "Auto memory", "Remember facts about you and your projects across sessions. Off until you turn it on.", func() {
			a.settingsToggle(c, "Auto memory", &p.MemoryEnabled)
		})
	})
}

func (a *App) personalizationSettings(c *ui.Context) {
	ui.Row(c.Key("agents-actions")).FillWidth().AlignItems(ui.Center).Children(func() {
		sectionTitle(c, tr(c, "Global instructions"))
	})
	input := designsystem.TextArea(c.Key("agents-draft"), &a.agentsDraft).FillWidth().Height(360).Label("AGENTS.md").Disabled(a.agentsLoading)
	a.settingsInputCommit(input, a.saveGlobalAgentsDraft)
	a.pluginInstructionsSettings(c)
}

func (a *App) pluginInstructionsSettings(c *ui.Context) {
	const kind = "instructions"
	hasInstructions := slices.ContainsFunc(a.state.Plugins.Installed, func(plugin contracts.InstalledPlugin) bool {
		return plugin.Enabled && slices.ContainsFunc(plugin.ManagedComponents, func(component contracts.PluginComponent) bool {
			return component.Kind == kind
		})
	})
	if !hasInstructions {
		return
	}
	sectionTitle(c, tr(c, "Plugin instructions"))
	search := a.capabilityQuery("Global instructions")
	designsystem.TextInput(c.Key("resource-search-Global instructions"), search).FillWidth().
		Label(tr(c, "Search plugin instructions")).Placeholder(tr(c, "Search"))
	if a.pluginComponentSettings(c, kind, strings.ToLower(strings.TrimSpace(*search))) == 0 {
		ui.Text(c, tr(c, "No matching plugin instructions")).TextColor(a.palette.Muted)
	}
}
