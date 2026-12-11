package desktop

import (
	"crypto/rand"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) editSubagent(profile *contracts.SubagentProfile) {
	a.errorText = ""
	state := &a.runtimeUI
	if state.subagentPendingID != "" {
		return
	}
	state.subagentOpen, state.subagentExisting = true, profile != nil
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
	query := a.customSubagentToolbar()
	a.settingsCard(func() {
		ui.Column().Key("subagent-list").Style(s.Width(s.Fill)).Children(func() {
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
	if fileSettings.open {
		a.fileSubagentModelDialog()
	}
	if a.runtimeUI.subagentOpen {
		if contracts.IsBuiltinSubagent(a.runtimeUI.subagent.ID) {
			a.subagentSettingsForm()
		} else {
			a.customSubagentForm()
		}
	}
}

func (a *App) builtinSubagentList(query string) int {
	c := ui.Current()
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
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.ResourceListRow(c.Key("subagent-row-"+profile.ID), a.palette.Border).Wrap().Children(func() {
			designsystem.RowButton().Grow(1).Width(180).MinWidth(0).Label(tr("Edit subagent") + " " + id).OnClick(func() { a.editSubagent(&profile) }).Children(func() {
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
				saveSelection()
			})
			if modelID != "" {
				a.renderSubagentReasoning(a.subagentModelByID(modelID), &reasoning, id, 112, saveSelection)
			}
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
	c := ui.Current()
	state := &a.runtimeUI
	title := "Add subagent"
	if state.subagentExisting {
		title = "Edit subagent"
	}
	a.settingsEditorDialog("subagent-editor-dialog", title, &state.subagentOpen, state.subagentPendingID != "", 800, state.subagentError, func() {
		a.settingsCard(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
				ui.Text(tr("Subagent type ID") + "  " + state.subagent.ID).Key("subagent-type-id")
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				designsystem.TextInput(c.Key("subagent-description"), &state.subagent.Description).Label(tr("Subagent description")).Placeholder(tr("Description"))
				designsystem.TextArea(c.Key("subagent-prompt"), &state.subagent.Prompt).Label(tr("Subagent prompt")).Placeholder(tr("Prompt")).Height(140)
				useProject := !state.subagent.SkipProjectInstructions
				designsystem.Checkbox(c.Key("subagent-project-instructions"), &useProject, tr("Use project instructions")).OnClick(func() { state.subagent.SkipProjectInstructions = !useProject })
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Available tools")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
				all := len(state.subagent.Tools) == 0
				designsystem.Checkbox(c.Key("subagent-all-tools"), &all, tr("All default tools")).OnClick(func() {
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
				for _, group := range [][]string{tools[:4], tools[4:]} {
					ui.Row().Style(s.Gap(12)).Children(func() {
						for _, name := range group {
							enabled := len(state.subagent.Tools) == 0 || slices.Contains(state.subagent.Tools, name)
							designsystem.Checkbox(c.Key("subagent-tool-"+name), &enabled, name).Label(tr("Available tools") + " " + name).Disabled(all).OnClick(func() {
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
				a.subagentModelPicker()
				a.renderSubagentReasoning(a.subagentSelectedModel(), &state.subagentReasoning, "", 0, func() {})
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if !a.subagentSelectionValid() {
					// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("The configured model or reasoning level is unavailable.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
				}

			})
		})
	}, func() { a.subagentFormActions() })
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
		textButton(tr("Cancel")).OnClick(func() { state.subagentOpen = false })
		primaryButton(tr("Save")).Disabled(strings.TrimSpace(state.subagent.Description) == "" || !a.subagentSelectionValid()).OnClick(func() {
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
