package desktop

import (
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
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

func (a *App) memorySettings() {
	p := &a.state.Settings.Personalization
	a.settingsCard(func() {
		a.settingsRow("Auto memory", "Remember facts about you and your projects across sessions. Off until you turn it on.", func() {
			a.settingsToggle("Auto memory", &p.MemoryEnabled)
		})
	})
}

func (a *App) personalizationSettings() {
	c := ui.Current()
	ui.Row().Key("agents-actions").Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		sectionTitle(tr("Global instructions"))
	})
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	input := designsystem.TextArea(c.Key("agents-draft"), &a.agentsDraft).FillWidth().Height(360).Label("AGENTS.md").Disabled(a.agentsLoading)
	a.settingsInputCommit(input, a.saveGlobalAgentsDraft)
	a.pluginInstructionsSettings()
}

func (a *App) pluginInstructionsSettings() {
	c := ui.Current()
	const kind = "instructions"
	hasInstructions := slices.ContainsFunc(a.state.Plugins.Installed, func(plugin contracts.InstalledPlugin) bool {
		return plugin.Enabled && slices.ContainsFunc(plugin.ManagedComponents, func(component contracts.PluginComponent) bool {
			return component.Kind == kind
		})
	})
	if !hasInstructions {
		return
	}
	sectionTitle(tr("Plugin instructions"))
	search := a.capabilityQuery("Global instructions")
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	designsystem.TextInput(c.Key("resource-search-Global instructions"), search).FillWidth().
		Label(tr("Search plugin instructions")).Placeholder(tr("Search"))
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.pluginComponentSettings(kind, strings.ToLower(strings.TrimSpace(*search))) == 0 {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("No matching plugin instructions")).Style(s.TextColor(a.palette.Muted))
	}
}
