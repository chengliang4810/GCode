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
	loaded               bool
	loading              *contracts.RefreshResources
	projectID, sessionID string
	visible              *ui.Signal[bool]
	revision             *ui.Signal[uint64]
	pendingID            string
	profile              contracts.SubagentProfile
	modelID, effort      string
	loadErr, error       string
}

func (a *App) requestFileSubagents() {
	state := &a.fileSubagentsUI
	command := contracts.RefreshResources{Action: contracts.ListFileAgents, ProjectID: a.projectID, SessionID: a.sessionID}
	state.loaded, state.loading, state.loadErr = true, &command, ""
	state.projectID, state.sessionID = command.ProjectID, command.SessionID
	a.dispatchWithResult(command, func(err error) bool {
		if state.loading != &command {
			return true
		}
		state.loading = nil
		if err != nil {
			state.loadErr = a.serviceError(err)
		}
		a.runtimeUI.refreshSubagent()
		return true
	})
}

func (a *App) fileSubagentSettings(query string) int {
	state := &a.fileSubagentsUI
	if state.loadErr != "" {
		inlineError(a.palette, "file-subagents-load-error", state.loadErr, 100)
		return 0
	}
	if state.loading != nil {
		return 0
	}
	var visible []contracts.SubagentProfile
	for _, profile := range a.state.UserResources.FileAgents {
		if profile.Source != contracts.SubagentProfileSourceGlobal && matchesResource(query, profile.Name, profile.Description, profile.SourcePath) {
			visible = append(visible, profile)
		}
	}
	for _, profile := range visible {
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
	if a.fileSubagentsUI.loading != nil || a.fileSubagentsUI.loadErr != "" {
		return nil
	}
	for _, profile := range a.state.UserResources.FileAgents {
		if profile.Source == contracts.SubagentProfileSourceGlobal && profile.SourcePath == path {
			return &profile
		}
	}
	return nil
}

func (a *App) fileSubagentModelSummary(profile contracts.SubagentProfile) {
	ui.Text(a.fileSubagentModelLabel(profile)).Key("file-subagent-model-label:"+profile.ID).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
	if issue := a.fileSubagentModelIssue(profile); issue != "" {
		ui.Text(issue).Key("file-subagent-model-issue:"+profile.ID).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Warning)))
	}
}

func (a *App) fileSubagentModelButton(profile contracts.SubagentProfile) {
	textButton(tr("Edit model")).Key("file-subagent-edit:" + profile.ID).Label(tr("Edit model") + " " + profile.Name).OnClick(func() {
		a.editFileSubagent(profile)
	})
}

// Settings receipts can arrive before the resource projection. The declaration
// belongs to the file, while the editable override belongs to Settings.
func (a *App) fileSubagentSelection(profile contracts.SubagentProfile) (*contracts.ModelSelection, bool) {
	settings := a.authoritativeSettings.Subagents
	if i := contracts.FileSubagentOverrideIndex(settings, profile); i >= 0 && (settings[i].ModelSet || settings[i].Model != nil) {
		return settings[i].Model, true
	}
	return profile.FileModel, false
}

func (a *App) editFileSubagent(profile contracts.SubagentProfile) {
	state := &a.fileSubagentsUI
	if state.pendingID != "" {
		return
	}
	state.profile, state.error = profile, ""
	state.modelID, state.effort = "", ""
	if model, override := a.fileSubagentSelection(profile); override {
		state.modelID = contracts.SubagentInheritModel
		if model != nil {
			state.modelID, state.effort = model.ModelID, model.Reasoning
		}
	}
	state.visible.Set(true)
}

func (a *App) fileSubagentModelLabel(profile contracts.SubagentProfile) string {
	if model, _ := a.fileSubagentSelection(profile); model != nil && model.ModelID != "" && model.ModelID != contracts.SubagentInheritModel {
		label := a.subagentModelByID(model.ModelID).Label
		if label == "" {
			label = model.ModelID
		}
		if model.Reasoning != "" {
			label += " / " + a.t(model.Reasoning)
		}
		return label
	}
	return a.t("Inherit conversation model")
}

func (a *App) fileSubagentModelIssue(profile contracts.SubagentProfile) string {
	if profile.ModelError != "" {
		return a.t(profile.ModelError)
	}
	model, _ := a.fileSubagentSelection(profile)
	if model != nil && model.ModelID != "" && model.ModelID != contracts.SubagentInheritModel && a.subagentModelByID(model.ModelID).ID == "" {
		return fmt.Sprintf(a.t("Model %s is unavailable on this host."), model.ModelID)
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
		return state.pendingID != ""
	}
	errorText := func() string {
		state.revision.Get()
		return state.error
	}
	a.drawSettingsDialogContent("file-subagent-editor", func() string { return tr("Edit model") }, state.visible, 520, busy, errorText, func() {
		ui.Text(state.profile.Name).Style(s.Width(s.Fill), s.FontWeight(600))
		ui.Text(a.fileSubagentModelLabel(state.profile)).Key("file-subagent-editor-effective-model").Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
		if issue := a.fileSubagentModelIssue(state.profile); issue != "" {
			ui.Text(issue).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Warning)))
		}
		a.renderSettingsModelPicker(state.modelID, 0, settingsModelPicker{
			label:   tr("Subagent model"),
			choices: []settingOption{{"", "Use file default"}, {contracts.SubagentInheritModel, "Inherit conversation model"}},
			selectID: func(id string) {
				if state.pendingID != "" {
					return
				}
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
			textButton(tr("Cancel")).Key("file-subagent-cancel").OnClick(func() { state.visible.Set(false) })
			primaryButton(tr("Save")).Key("file-subagent-save").OnClick(a.saveFileSubagentModel)
		})
	})
}

func (a *App) saveFileSubagentModel() {
	state := &a.fileSubagentsUI
	if state.pendingID != "" || !state.visible.Peek() {
		return
	}
	if state.modelID != "" && state.modelID != contracts.SubagentInheritModel && a.subagentModelByID(state.modelID).ID == "" {
		state.error = a.t("Select a configured model or inherit the conversation model.")
		state.refresh()
		return
	}
	settings := a.state.Settings
	settings.Subagents = contracts.CloneSubagentProfiles(settings.Subagents)
	index := contracts.FileSubagentOverrideIndex(settings.Subagents, state.profile)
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
	id := contracts.NewID("file-subagent-save")
	state.pendingID, state.error = id, ""
	state.refresh()
	a.state.Settings.Subagents = settings.Subagents
	a.saveSettingsWithID(id)
}

func (a *App) fileSubagentSaveFinished(id string, err error) bool {
	state := &a.fileSubagentsUI
	if id == "" || state.pendingID != id {
		return false
	}
	state.pendingID = ""
	if err != nil {
		state.error = a.serviceError(err)
	} else {
		state.visible.Set(false)
	}
	state.refresh()
	return true
}

func (state *fileSubagentSettingsState) refresh() {
	state.revision.Set(state.revision.Peek() + 1)
}
