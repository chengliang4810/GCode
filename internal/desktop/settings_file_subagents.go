package desktop

import (
	"fmt"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fileSubagentSettingsState struct {
	loaded, loading bool
	projectID       string
	visible         *ui.Signal[bool]
	revision        *ui.Signal[uint64]
	saving          bool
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

func (a *App) fileSubagentSettings(query string) int {
	state := &a.fileSubagentsUI
	var visible []contracts.SubagentProfile
	for _, profile := range a.state.UserResources.FileAgents {
		if profile.Source != contracts.SubagentProfileSourceGlobal && matchesResource(query, profile.Name, profile.Description, profile.SourcePath) {
			visible = append(visible, profile)
		}
	}
	if state.loadErr != "" {
		a.settingsInlineError("file-subagents-load-error", state.loadErr, 100)
	}
	for _, profile := range visible {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.ResourceListRow(a.palette.Border).Key("file-subagent:" + profile.ID).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				controlResourceNameWithTag(profile.Name, tr("Custom"))
				a.fileSubagentModelSummary(profile)
			})
			a.fileSubagentModelButton(profile)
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

func (a *App) fileSubagentModelSummary(profile contracts.SubagentProfile) {
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(a.fileSubagentModelLabel(profile)).Key("file-subagent-model-label:"+profile.ID).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if issue := a.fileSubagentModelIssue(profile); issue != "" {
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(issue).Key("file-subagent-model-issue:"+profile.ID).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Warning)))
	}
}

func (a *App) fileSubagentModelButton(profile contracts.SubagentProfile) {
	state := &a.fileSubagentsUI
	// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
	textButton(tr("Edit model")).Key("file-subagent-edit:" + profile.ID).Label(tr("Edit model") + " " + profile.Name).OnClick(func() {
		state.profile, state.error = profile, ""
		state.modelID, state.effort = "", ""
		if profile.ModelSource == contracts.SubagentModelSourceSettings {
			state.modelID = contracts.SubagentInheritModel
			if profile.Model != nil {
				state.modelID, state.effort = profile.Model.ModelID, profile.Model.Reasoning
			}
		}
		state.visible.Set(true)
	})
}

func (a *App) fileSubagentModelLabel(profile contracts.SubagentProfile) string {
	if profile.Model != nil && profile.Model.ModelID != "" && profile.Model.ModelID != contracts.SubagentInheritModel {
		label := a.subagentModelByID(profile.Model.ModelID).Label
		if label == "" {
			label = profile.Model.ModelID
		}
		if profile.Model.Reasoning != "" {
			label += " / " + a.t(profile.Model.Reasoning)
		}
		return label
	}
	return a.t("Inherit conversation model")
}

func (a *App) fileSubagentModelIssue(profile contracts.SubagentProfile) string {
	if profile.ModelError != "" {
		return a.t(profile.ModelError)
	}
	if profile.ModelStatus == contracts.SubagentModelStatusMissing && profile.Model != nil {
		return fmt.Sprintf(a.t("Model %s is unavailable on this host."), profile.Model.ModelID)
	}
	return ""
}

func (a *App) fileSubagentModelDialog() {
	state := &a.fileSubagentsUI
	if state.visible == nil {
		state.visible = ui.NewSignal(false)
		state.revision = ui.NewSignal(uint64(0))
	}
	busy := func() bool {
		state.revision.Get()
		return state.saving
	}
	errorText := func() string {
		state.revision.Get()
		return state.error
	}
	a.drawSettingsDialogContent("file-subagent-editor", func() string { return tr("Edit model") }, state.visible, 520, busy, errorText, func() {
		ui.Text(state.profile.Name).Style(s.Width(s.Fill), s.FontWeight(600))
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.fileSubagentModelLabel(state.profile)).Key("file-subagent-editor-effective-model").Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if issue := a.fileSubagentModelIssue(state.profile); issue != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(issue).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Warning)))
		}
		a.renderSettingsModelPicker(state.modelID, 0, settingsModelPicker{
			label: tr("Subagent model"), providers: a.state.Providers, models: a.state.Models,
			choices: []settingOption{{"", "Use file default"}, {contracts.SubagentInheritModel, "Inherit conversation model"}},
			selectID: func(id string) {
				state.modelID, state.effort, state.error = id, "", ""
				state.refresh()
			},
		})
		ui.Dynamic(func() {
			state.revision.Get()
			levels := a.subagentModelByID(state.modelID).ReasoningLevels
			if len(levels) > 0 {
				options := []settingOption{{"", "Default"}}
				for _, level := range levels {
					options = append(options, settingOption{level, level})
				}
				a.resourceSelect("file-subagent-effort", "Subagent reasoning level", &state.effort, options)
			}
		})
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).Key("file-subagent-cancel").Disabled(busy).OnClick(func() { state.visible.Set(false) })
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Save")).Key("file-subagent-save").Disabled(busy).OnClick(a.saveFileSubagentModel)
		})
	})
}

func (a *App) saveFileSubagentModel() {
	state := &a.fileSubagentsUI
	if state.saving {
		return
	}
	if state.modelID != "" && state.modelID != contracts.SubagentInheritModel && a.subagentModelByID(state.modelID).ID == "" {
		state.error = a.t("Select a configured model or inherit the conversation model.")
		state.refresh()
		return
	}
	settings := a.state.Settings
	settings.Subagents = contracts.CloneSubagentProfiles(settings.Subagents)
	index := slices.IndexFunc(settings.Subagents, func(saved contracts.SubagentProfile) bool { return saved.ID == state.profile.ID })
	if state.modelID == "" {
		if index < 0 {
			state.visible.Set(false)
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
	state.refresh()
	a.dispatchWithResult(contracts.Command{Kind: "settings.update", Settings: &settings}, func(err error) bool {
		state.saving = false
		if err != nil {
			state.error = a.t(err.Error())
			state.refresh()
			return true
		}
		state.refresh()
		state.visible.Set(false)
		return true
	})
}

func (state *fileSubagentSettingsState) refresh() {
	state.revision.Set(state.revision.Peek() + 1)
}
