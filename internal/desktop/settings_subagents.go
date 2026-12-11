package desktop

import (
	"crypto/rand"
	"reflect"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (state *runtimeSettingsState) subagentVisibility() *ui.Signal[bool] {
	if state.subagentVisible == nil {
		state.subagentVisible = ui.NewSignal(false)
	}
	return state.subagentVisible
}

func (state *runtimeSettingsState) subagentUpdates() *ui.Signal[uint64] {
	if state.subagentRevision == nil {
		state.subagentRevision = ui.NewSignal(uint64(0))
	}
	return state.subagentRevision
}

func (state *runtimeSettingsState) refreshSubagent() {
	revision := state.subagentUpdates()
	revision.Set(revision.Peek() + 1)
}

func (a *App) editSubagent(profile *contracts.SubagentProfile) {
	a.setError("")
	state := &a.runtimeUI
	if state.subagentPendingID != "" {
		return
	}
	state.subagentExisting = profile != nil
	state.subagent = contracts.SubagentProfile{ID: "agent-" + rand.Text()}
	state.subagentModel, state.subagentReasoning = "", ""
	state.subagentError, state.subagentFieldErrors = "", nil
	state.subagentToolsCustom = false
	if profile != nil {
		state.subagent = contracts.CloneSubagentProfiles([]contracts.SubagentProfile{*profile})[0]
		state.subagentToolsCustom = len(profile.Tools) > 0
		if profile.Model != nil {
			state.subagentModel, state.subagentReasoning = profile.Model.ModelID, profile.Model.Reasoning
		}
	}
	state.refreshSubagent()
	state.subagentVisibility().Set(true)
}

func (a *App) subagentSelectedModel() contracts.Model {
	return a.subagentModelByID(a.runtimeUI.subagentModel)
}

func (a *App) subagentModelByID(id string) contracts.Model {
	for _, candidate := range a.state.Models {
		if candidate.ID == id {
			return candidate
		}
	}
	if contracts.IsVirtualModel(id) {
		if route, ok := contracts.FindVirtualRoute(a.state.VirtualRoutes, id, false); ok {
			return contracts.Model{ID: route.ModelKey(), Label: route.Name, ProviderID: contracts.VirtualRouteProviderID}
		}
	}
	return contracts.Model{}
}

func (a *App) subagentModelChanged() {
	state := &a.runtimeUI
	delete(state.subagentFieldErrors, "model")
	state.subagentReasoning = defaultSubagentReasoning(a.subagentSelectedModel())
	state.refreshSubagent()
}

func defaultSubagentReasoning(model contracts.Model) string {
	if contracts.IsVirtualModel(model.ID) {
		return ""
	}
	if levels := model.ReasoningLevels; len(levels) > 0 {
		return levels[len(levels)-1]
	}
	return ""
}

func (a *App) subagentSelectionValid() bool {
	state := &a.runtimeUI
	if state.subagentModel == "" {
		return true
	}
	selected := a.subagentSelectedModel()
	if selected.ID == "" {
		return false
	}
	if contracts.IsVirtualModel(selected.ID) && state.subagentReasoning == "" {
		return true
	}
	if len(selected.ReasoningLevels) == 0 {
		return state.subagentReasoning == ""
	}
	return slices.Contains(selected.ReasoningLevels, state.subagentReasoning)
}

func (a *App) subagentSettings() {
	fileSettings := &a.fileSubagentsUI
	if a.win != nil && (!fileSettings.loaded || fileSettings.projectID != a.projectID) && !fileSettings.loading {
		a.requestFileSubagents()
	}
	search := a.customSubagentToolbar()
	type listState struct {
		profiles, fileAgents []contracts.SubagentProfile
		globals              contracts.GlobalResourceState
		revision             uint64
	}
	list := ui.NewMemoFunc(func() listState {
		a.transcriptUpdates().Get()
		return listState{
			profiles: a.state.Settings.Subagents, fileAgents: a.state.UserResources.FileAgents,
			globals: a.state.UserResources.GlobalAgents, revision: a.runtimeUI.subagentUpdates().Get(),
		}
	}, func(before, after listState) bool { return reflect.DeepEqual(before, after) })
	a.settingsCard(func() {
		ui.Column().Key("subagent-list").Style(s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				list.Get()
				query := search()
				found := a.builtinSubagentList(query)
				found += a.customSubagentList(query)
				found += a.globalResourceSettings(query, a.state.UserResources.GlobalAgents, globalAgentLabels)
				found += a.pluginComponentSettings("agents", query)
				found += a.fileSubagentSettings(query)
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if found == 0 {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("No matching subagents")).Style(s.TextColor(a.palette.Muted))
				}
			})
		})
	})
	if fileSettings.open {
		a.fileSubagentModelDialog()
	}
	a.subagentEditor()
}

func (a *App) subagentEditor() {
	state := &a.runtimeUI
	visible := state.subagentVisibility()
	revision := state.subagentUpdates()
	busy := func() bool {
		revision.Get()
		return state.subagentPendingID != ""
	}
	title := func() string {
		revision.Get()
		if state.subagentExisting {
			return tr("Edit subagent")
		}
		return tr("Add subagent")
	}
	errorText := func() string {
		revision.Get()
		return state.subagentError
	}
	ui.Watch(visible.Get, func(shown, _ bool) {
		if !shown && busy() {
			visible.Set(true)
		}
	})
	a.drawSettingsDialogContent("subagent-editor-dialog", title, visible, 800, busy, errorText, func() {
		ui.Column().Style(s.Width(s.Fill)).Disabled(busy).Children(func() {
			if contracts.IsBuiltinSubagent(state.subagent.ID) {
				a.subagentSettingsForm()
			} else {
				a.customSubagentForm()
			}
		})
	}, func() {
		if contracts.IsBuiltinSubagent(state.subagent.ID) {
			a.subagentFormActions()
		} else {
			a.customSubagentActions()
		}
	})
}

func (a *App) builtinSubagentList(query string) int {
	found := 0
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, profile := range contracts.EffectiveSubagentProfiles(a.state.Settings.Subagents) {
		if !contracts.IsBuiltinSubagent(profile.ID) {
			continue
		}
		id := profile.ID
		if !matchesResource(query, id, profile.Description) {
			continue
		}
		found++
		designsystem.ResourceListRow(a.palette.Border).Key("subagent-row-" + profile.ID).Style(s.Wrap(true)).Children(func() {
			designsystem.RowButton().Style(s.Grow(1), s.Width(180), s.MinWidth(0)).Label(tr("Edit subagent") + " " + id).OnClick(func() { a.editSubagent(&profile) }).Children(func() {
				ui.Column().Style(s.MinWidth(0), s.Gap(3)).Children(func() {
					controlResourceNameWithTag(id, tr("Built-in"))
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(profile.Description).Style(s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
				})
			})
			modelID, reasoning := "", ""
			if profile.Model != nil {
				modelID, reasoning = profile.Model.ModelID, profile.Model.Reasoning
			}
			modelChoice := ui.NewSignal(modelID)
			saveSelection := func() {
				profile.Model = nil
				if modelID != "" {
					profile.Model = &contracts.ModelSelection{ModelID: modelID, Reasoning: reasoning}
				}
				a.storeSubagentProfile(profile)
				a.saveSettings()
			}
			a.renderSubagentModelPicker(&modelID, id, 180, func() {
				reasoning = defaultSubagentReasoning(a.subagentModelByID(modelID))
				modelChoice.Set(modelID)
				saveSelection()
			})
			ui.DynamicOn(modelChoice.Get, func(idOfModel string) {
				if idOfModel != "" {
					a.renderSubagentReasoning(a.subagentModelByID(idOfModel), &reasoning, id, 112, saveSelection)
				}
			})
			enabled := !profile.Disabled
			// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
			a.controlSwitch(&enabled, tr("Enable")+" "+id, false, func(enabled bool) {
				profile.Disabled = !enabled
				a.storeSubagentProfile(profile)
				a.saveSettings()
			})
		})
	}
	return found
}

func (a *App) storeSubagentProfile(profile contracts.SubagentProfile) {
	profiles := contracts.CloneSubagentProfiles(a.state.Settings.Subagents)
	index := slices.IndexFunc(profiles, func(candidate contracts.SubagentProfile) bool { return candidate.ID == profile.ID })
	if index < 0 {
		profiles = append(profiles, profile)
	} else {
		profiles[index] = profile
	}
	a.state.Settings.Subagents = profiles
}

func (a *App) subagentSettingsForm() {
	state := &a.runtimeUI

	a.settingsCard(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			ui.Text(tr("Subagent type ID") + "  " + state.subagent.ID).Key("subagent-type-id")
			description := designsystem.TextInput(&state.subagent.Description).Placeholder(tr("Description")).OnChange(state.refreshSubagent)
			description.Element.Key("subagent-description").Label(tr("Subagent description"))
			prompt := designsystem.TextArea(&state.subagent.Prompt).Placeholder(tr("Prompt"))
			prompt.Element.Key("subagent-prompt").Label(tr("Subagent prompt")).Style(s.Height(140))
			useProject := !state.subagent.SkipProjectInstructions
			designsystem.Checkbox(&useProject, tr("Use project instructions")).Key("subagent-project-instructions").OnChange(func() { state.subagent.SkipProjectInstructions = !useProject })
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Available tools")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			all := len(state.subagent.Tools) == 0
			defaults := ui.NewSignal(all)
			designsystem.Checkbox(&all, tr("All default tools")).Key("subagent-all-tools").OnChange(func() {
				defaults.Set(all)
				if all {
					state.subagent.Tools = nil
				} else {
					state.subagent.Tools = []string{"Read", "ListDirectory", "Glob", "Grep"}
				}
			})
			tools := []string{"Read", "ListDirectory", "Glob", "Grep", "Bash", "Write", "Edit", "AskUserQuestion"}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if contracts.IsReadOnlySubagent(state.subagent.ID) {
				tools = tools[:4]
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("This built-in agent can only inspect files.")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
			ui.DynamicOn(defaults.Get, func(_ bool) {
				for _, group := range [][]string{tools[:4], tools[4:]} {
					ui.Row().Style(s.Gap(12)).Children(func() {
						for _, name := range group {
							enabled := len(state.subagent.Tools) == 0 || slices.Contains(state.subagent.Tools, name)
							designsystem.Checkbox(&enabled, name).Key("subagent-tool-" + name).Label(tr("Available tools") + " " + name).Disabled(defaults.Get).OnChange(func() {
								if enabled {
									if !slices.Contains(state.subagent.Tools, name) {
										state.subagent.Tools = append(state.subagent.Tools, name)
									}
								} else if len(state.subagent.Tools) > 1 {
									state.subagent.Tools = slices.DeleteFunc(state.subagent.Tools, func(candidate string) bool { return candidate == name })
								}
							})
						}
					})
				}
			})
			a.subagentModelPicker()
			ui.DynamicOn(func() string {
				state.subagentUpdates().Get()
				return state.subagentModel
			}, func(string) {
				a.renderSubagentReasoning(a.subagentSelectedModel(), &state.subagentReasoning, "", 0, state.refreshSubagent)
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			ui.Show(func() bool {
				state.subagentUpdates().Get()
				return !a.subagentSelectionValid()
			}, func() {
				ui.Text(tr("The configured model or reasoning level is unavailable.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
			})

		})
	})
}

func (a *App) subagentModelPicker() {
	routesOnly := contracts.IsFileSubagentProfile(a.runtimeUI.subagent)
	a.renderSubagentModelPickerMode(&a.runtimeUI.subagentModel, "", 0, routesOnly, a.subagentModelChanged)
}

func (a *App) renderSubagentModelPicker(modelID *string, name string, width float32, changed func()) {
	a.renderSubagentModelPickerMode(modelID, name, width, false, changed)
}

// renderSubagentRoutePicker is used for file-backed agents and team member
// overrides. Those declarations are portable between hosts, so exposing a
// concrete provider/model here would make a local setting silently unusable on
// another machine. Settings-created profiles continue to use the full picker.
func (a *App) renderSubagentRoutePicker(modelID *string, name string, width float32, changed func()) {
	a.renderSubagentModelPickerMode(modelID, name, width, true, changed)
}

func (a *App) renderSubagentModelPickerMode(modelID *string, name string, width float32, routesOnly bool, changed func()) {
	providers, models := a.routePickerProjection()
	if !routesOnly {
		concreteProviders := slices.DeleteFunc(slices.Clone(a.state.Providers), func(provider contracts.Provider) bool {
			return provider.ID == contracts.VirtualRouteProviderID
		})
		concreteModels := slices.DeleteFunc(slices.Clone(a.state.Models), func(model contracts.Model) bool {
			return model.ProviderID == contracts.VirtualRouteProviderID
		})
		providers = append(concreteProviders, providers...)
		models = append(concreteModels, models...)
	}
	a.renderSettingsModelPicker(*modelID, width, settingsModelPicker{
		label: strings.TrimSpace(tr("Subagent model") + " " + name), optionLabel: tr("Subagent model"),
		providers: providers, models: models,
		routesOnly: routesOnly,
		choices:    []settingOption{{"", "Inherit conversation model"}},
		selectID:   func(id string) { *modelID = id; changed() },
	})
}

func (a *App) subagentFormActions() {
	state := &a.runtimeUI
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
		textButton(tr("Cancel")).OnClick(func() { state.subagentVisibility().Set(false) })
		primaryButton(tr("Save")).Disabled(func() bool {
			state.subagentUpdates().Get()
			return state.subagentPendingID != "" || strings.TrimSpace(state.subagent.Description) == "" || !a.subagentSelectionValid()
		}).OnClick(func() {
			defer state.refreshSubagent()
			state.subagentError = ""
			profile := state.subagent
			profile.Description, profile.Prompt = strings.TrimSpace(profile.Description), strings.TrimSpace(profile.Prompt)
			profile.Model = nil
			if state.subagentModel != "" {
				profile.Model = &contracts.ModelSelection{ModelID: state.subagentModel, Reasoning: state.subagentReasoning}
			}
			profiles := contracts.CloneSubagentProfiles(a.state.Settings.Subagents)
			index := slices.IndexFunc(profiles, func(candidate contracts.SubagentProfile) bool { return candidate.ID == profile.ID })
			if index >= 0 {
				profiles[index] = profile
			} else {
				profiles = append(profiles, profile)
			}
			if err := contracts.ValidateSubagentProfiles(profiles); err != nil {
				state.subagentError = err.Error()
				return
			}
			a.state.Settings.Subagents = profiles
			a.startSubagentSave(profile.ID, true)
		})
	})
}
