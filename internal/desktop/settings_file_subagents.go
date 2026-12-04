package desktop

import (
	"fmt"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

type fileSubagentSettingsState struct {
	loaded, loading bool
	projectID       string
	open, saving    bool
	profile         contracts.SubagentProfile
	modelID, effort string
	loadErr, error  string
}

func (a *App) requestFileSubagents() {
	state := &a.fileSubagentsUI
	state.loaded, state.loading, state.projectID, state.loadErr = true, true, a.projectID, ""
	a.dispatchWithResult(contracts.Command{Kind: "resource.fileAgents.list", ProjectID: a.projectID, SessionID: a.sessionID}, func(err error) bool {
		state.loading = false
		if err != nil {
			state.loadErr = a.t(err.Error())
		}
		return true
	})
}

func (a *App) fileSubagentSettings(c *ui.Context, query string) int {
	state := &a.fileSubagentsUI
	var visible []contracts.SubagentProfile
	for _, profile := range a.state.UserResources.FileAgents {
		if profile.Source != contracts.SubagentProfileSourceGlobal && matchesResource(query, profile.Name, profile.Description, profile.SourcePath) {
			visible = append(visible, profile)
		}
	}
	if state.loadErr != "" {
		a.settingsInlineError(c, "file-subagents-load-error", state.loadErr, 100)
	}
	for _, profile := range visible {
		designsystem.ResourceListRow(c.Key("file-subagent:"+profile.ID), a.palette.Border).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				controlResourceNameWithTag(c, profile.Name, tr(c, "Custom"))
				a.fileSubagentModelSummary(c, profile)
			})
			a.fileSubagentModelButton(c, profile)
		})
	}
	return len(visible)
}

func (a *App) globalFileSubagent(path string) *contracts.SubagentProfile {
	for _, profile := range a.state.UserResources.FileAgents {
		if profile.Source == contracts.SubagentProfileSourceGlobal && profile.SourcePath == path {
			return &profile
		}
	}
	return nil
}

func (a *App) fileSubagentModelSummary(c *ui.Context, profile contracts.SubagentProfile) {
	ui.Text(c.Key("file-subagent-model-label:"+profile.ID), a.fileSubagentModelLabel(profile)).FillWidth().Wrap().TextColor(a.palette.Muted)
	if issue := a.fileSubagentModelIssue(profile); issue != "" {
		ui.Text(c.Key("file-subagent-model-issue:"+profile.ID), issue).FillWidth().Wrap().TextColor(a.palette.Readable(a.palette.Warning))
	}
}

func (a *App) fileSubagentModelButton(c *ui.Context, profile contracts.SubagentProfile) {
	state := &a.fileSubagentsUI
	textButton(c.Key("file-subagent-edit:"+profile.ID), tr(c, "Edit model")).Label(tr(c, "Edit model") + " " + profile.Name).OnClick(func() {
		state.open, state.profile, state.error = true, profile, ""
		state.modelID, state.effort = "", ""
		if profile.ModelSource == contracts.SubagentModelSourceSettings {
			state.modelID = contracts.SubagentInheritModel
			if profile.Model != nil {
				state.modelID, state.effort = profile.Model.ModelID, profile.Model.Reasoning
			}
		}
	})
}

func (a *App) fileSubagentModelLabel(profile contracts.SubagentProfile) string {
	if profile.Model != nil {
		if route, ok := contracts.FindVirtualRoute(a.state.VirtualRoutes, profile.Model.ModelID, false); ok {
			label := route.Name
			if profile.Model.Reasoning != "" {
				label += " / " + a.t(profile.Model.Reasoning)
			}
			return label
		}
	}
	return a.t("Inherit conversation model")
}

func (a *App) fileSubagentModelIssue(profile contracts.SubagentProfile) string {
	if profile.ModelError != "" {
		return a.t(profile.ModelError)
	}
	if profile.ModelStatus == contracts.SubagentModelStatusMissing && profile.Model != nil {
		if profile.ModelSource == contracts.SubagentModelSourceFile {
			if route, ok := contracts.FindVirtualRoute(a.state.VirtualRoutes, profile.Model.ModelID, true); ok && route.Builtin && route.Alias != "" {
				return fmt.Sprintf(a.t("Use the built-in route name %s in the agent file."), route.Name)
			}
		}
		return fmt.Sprintf(a.t("Virtual route %s is unavailable on this host."), profile.Model.ModelID)
	}
	return ""
}

func (a *App) fileSubagentModelDialog(c *ui.Context) {
	state := &a.fileSubagentsUI
	a.settingsEditorDialog(c, "file-subagent-editor", "Edit model", &state.open, state.saving, 520, state.error, func() {
		ui.Text(c, state.profile.Name).FillWidth().Wrap().FontWeight(600)
		ui.Text(c.Key("file-subagent-editor-effective-model"), a.fileSubagentModelLabel(state.profile)).FillWidth().Wrap().FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
		if issue := a.fileSubagentModelIssue(state.profile); issue != "" {
			ui.Text(c, issue).FillWidth().Wrap().TextColor(a.palette.Readable(a.palette.Warning))
		}
		providers, models := a.routePickerProjection()
		a.renderSettingsModelPicker(c, state.modelID, 0, settingsModelPicker{
			label: tr(c, "Subagent model"), providers: providers, models: models, routesOnly: true,
			choices: []settingOption{{"", "Use file default"}, {contracts.SubagentInheritModel, "Inherit conversation model"}},
			selectID: func(id string) {
				state.modelID, state.effort, state.error = id, "", ""
			},
		})
		levels := a.subagentModelByID(state.modelID).ReasoningLevels
		if len(levels) > 0 {
			options := []settingOption{{"", "Default"}}
			for _, level := range levels {
				options = append(options, settingOption{level, level})
			}
			a.resourceSelect(c, "file-subagent-effort", "Subagent reasoning level", &state.effort, options)
		}
	}, func() {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("file-subagent-cancel"), tr(c, "Cancel")).Disabled(state.saving).OnClick(func() { state.open = false })
			primaryButton(c.Key("file-subagent-save"), tr(c, "Save")).Disabled(state.saving).OnClick(a.saveFileSubagentModel)
		})
	})
}

func (a *App) saveFileSubagentModel() {
	state := &a.fileSubagentsUI
	if state.saving {
		return
	}
	if state.modelID != "" && state.modelID != contracts.SubagentInheritModel && !contracts.IsVirtualModel(state.modelID) {
		state.error = a.t("Select a virtual route or inherit the conversation model.")
		return
	}
	settings := a.state.Settings
	settings.Subagents = contracts.CloneSubagentProfiles(settings.Subagents)
	index := slices.IndexFunc(settings.Subagents, func(saved contracts.SubagentProfile) bool { return saved.ID == state.profile.ID })
	if state.modelID == "" {
		if index < 0 {
			state.open = false
			return
		}
		if contracts.IsFileSubagentProfile(settings.Subagents[index]) && !settings.Subagents[index].Disabled {
			settings.Subagents = slices.Delete(settings.Subagents, index, index+1)
		} else {
			profile := &settings.Subagents[index]
			profile.Model, profile.ModelSet, profile.ModelSource = nil, false, ""
		}
	} else {
		profile := contracts.SubagentProfile{ID: state.profile.ID, Name: state.profile.Name, Description: state.profile.Description,
			Source: state.profile.Source, ModelSet: true, ModelSource: contracts.SubagentModelSourceSettings}
		if index >= 0 {
			profile = settings.Subagents[index]
			profile.Model, profile.ModelSet, profile.ModelSource = nil, true, contracts.SubagentModelSourceSettings
		}
		if state.modelID != contracts.SubagentInheritModel {
			profile.Model = &contracts.ModelSelection{ModelID: state.modelID, Reasoning: state.effort}
		}
		if index < 0 {
			settings.Subagents = append(settings.Subagents, profile)
		} else {
			settings.Subagents[index] = profile
		}
	}
	state.saving, state.error = true, ""
	a.dispatchWithResult(contracts.Command{Kind: "settings.update", Settings: &settings}, func(err error) bool {
		state.saving = false
		if err != nil {
			state.error = a.t(err.Error())
			return true
		}
		state.open = false
		return true
	})
}
