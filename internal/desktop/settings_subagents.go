package desktop

import (
	"crypto/rand"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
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

func (a *App) subagentSettings(c *ui.Context) {
	fileSettings := &a.fileSubagentsUI
	if a.win != nil && (!fileSettings.loaded || fileSettings.projectID != a.projectID) && !fileSettings.loading {
		a.requestFileSubagents()
	}
	query := a.customSubagentToolbar(c)
	a.settingsCard(c, func() {
		ui.Column(c.Key("subagent-list")).FillWidth().Children(func() {
			found := a.builtinSubagentList(c, query)
			found += a.customSubagentList(c, query)
			found += a.globalResourceSettings(c, query, a.state.UserResources.GlobalAgents, globalAgentLabels)
			found += a.pluginComponentSettings(c, "agents", query)
			found += a.fileSubagentSettings(c, query)
			if found == 0 {
				ui.Text(c, tr(c, "No matching subagents")).TextColor(a.palette.Muted)
			}
		})
	})
	if fileSettings.open {
		a.fileSubagentModelDialog(c)
	}
	if a.runtimeUI.subagentOpen {
		if contracts.IsBuiltinSubagent(a.runtimeUI.subagent.ID) {
			a.subagentSettingsForm(c)
		} else {
			a.customSubagentForm(c)
		}
	}
}

func (a *App) builtinSubagentList(c *ui.Context, query string) int {
	found := 0
	for _, profile := range contracts.EffectiveSubagentProfiles(a.state.Settings.Subagents) {
		if !contracts.IsBuiltinSubagent(profile.ID) {
			continue
		}
		id := profile.ID
		if !matchesResource(query, id, profile.Description) {
			continue
		}
		found++
		designsystem.ResourceListRow(c.Key("subagent-row-"+profile.ID), a.palette.Border).Wrap().Children(func() {
			designsystem.RowButton(c).Grow(1).Width(180).MinWidth(0).Label(tr(c, "Edit subagent") + " " + id).OnClick(func() { a.editSubagent(&profile) }).Children(func() {
				ui.Column(c).MinWidth(0).Gap(3).Children(func() {
					controlResourceNameWithTag(c, id, tr(c, "Built-in"))
					ui.Text(c, profile.Description).MinWidth(0).Wrap().FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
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
			a.renderSubagentModelPicker(c, &modelID, id, 180, func() {
				reasoning = defaultSubagentReasoning(a.subagentModelByID(modelID))
				saveSelection()
			})
			if modelID != "" {
				a.renderSubagentReasoning(c, a.subagentModelByID(modelID), &reasoning, id, 112, saveSelection)
			}
			enabled := !profile.Disabled
			a.controlSwitch(c.Key("enabled"), &enabled, tr(c, "Enable")+" "+id, false, func(enabled bool) {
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

func (a *App) subagentSettingsForm(c *ui.Context) {
	state := &a.runtimeUI
	title := "Add subagent"
	if state.subagentExisting {
		title = "Edit subagent"
	}
	a.settingsEditorDialog(c, "subagent-editor-dialog", title, &state.subagentOpen, state.subagentPendingID != "", 800, state.subagentError, func() {
		a.settingsCard(c, func() {
			ui.Column(c).FillWidth().Padding(16).Gap(10).Children(func() {
				ui.Text(c.Key("subagent-type-id"), tr(c, "Subagent type ID")+"  "+state.subagent.ID)
				designsystem.TextInput(c.Key("subagent-description"), &state.subagent.Description).Label(tr(c, "Subagent description")).Placeholder(tr(c, "Description"))
				designsystem.TextArea(c.Key("subagent-prompt"), &state.subagent.Prompt).Label(tr(c, "Subagent prompt")).Placeholder(tr(c, "Prompt")).Height(140)
				useProject := !state.subagent.SkipProjectInstructions
				designsystem.Checkbox(c.Key("subagent-project-instructions"), &useProject, tr(c, "Use project instructions")).OnClick(func() { state.subagent.SkipProjectInstructions = !useProject })
				ui.Text(c, tr(c, "Available tools")).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
				all := len(state.subagent.Tools) == 0
				designsystem.Checkbox(c.Key("subagent-all-tools"), &all, tr(c, "All default tools")).OnClick(func() {
					if all {
						state.subagent.Tools = nil
					} else {
						state.subagent.Tools = []string{"Read", "ListDirectory", "Glob", "Grep"}
					}
				})
				tools := []string{"Read", "ListDirectory", "Glob", "Grep", "Bash", "Write", "Edit", "AskUserQuestion"}
				if contracts.IsReadOnlySubagent(state.subagent.ID) {
					tools = tools[:4]
					ui.Text(c, tr(c, "This built-in agent can only inspect files.")).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
				}
				for _, group := range [][]string{tools[:4], tools[4:]} {
					ui.Row(c).Gap(12).Children(func() {
						for _, name := range group {
							enabled := len(state.subagent.Tools) == 0 || slices.Contains(state.subagent.Tools, name)
							designsystem.Checkbox(c.Key("subagent-tool-"+name), &enabled, name).Label(tr(c, "Available tools") + " " + name).Disabled(all).OnClick(func() {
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
				a.subagentModelPicker(c)
				a.renderSubagentReasoning(c, a.subagentSelectedModel(), &state.subagentReasoning, "", 0, func() {})
				if !a.subagentSelectionValid() {
					ui.Text(c, tr(c, "The configured model or reasoning level is unavailable.")).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Readable(a.palette.Danger))
				}

			})
		})
	}, func() { a.subagentFormActions(c) })
}

func (a *App) subagentModelPicker(c *ui.Context) {
	routesOnly := contracts.IsFileSubagentProfile(a.runtimeUI.subagent)
	a.renderSubagentModelPickerMode(c, &a.runtimeUI.subagentModel, "", 0, routesOnly, a.subagentModelChanged)
}

func (a *App) renderSubagentModelPicker(c *ui.Context, modelID *string, name string, width float32, changed func()) {
	a.renderSubagentModelPickerMode(c, modelID, name, width, false, changed)
}

// renderSubagentRoutePicker is used for file-backed agents and team member
// overrides. Those declarations are portable between hosts, so exposing a
// concrete provider/model here would make a local setting silently unusable on
// another machine. Settings-created profiles continue to use the full picker.
func (a *App) renderSubagentRoutePicker(c *ui.Context, modelID *string, name string, width float32, changed func()) {
	a.renderSubagentModelPickerMode(c, modelID, name, width, true, changed)
}

func (a *App) renderSubagentModelPickerMode(c *ui.Context, modelID *string, name string, width float32, routesOnly bool, changed func()) {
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
	a.renderSettingsModelPicker(c, *modelID, width, settingsModelPicker{
		label: strings.TrimSpace(tr(c, "Subagent model") + " " + name), optionLabel: tr(c, "Subagent model"),
		providers: providers, models: models,
		routesOnly: routesOnly,
		choices:    []settingOption{{"", "Inherit conversation model"}},
		selectID:   func(id string) { *modelID = id; changed() },
	})
}

func (a *App) subagentFormActions(c *ui.Context) {
	state := &a.runtimeUI
	ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
		textButton(c, tr(c, "Cancel")).OnClick(func() { state.subagentOpen = false })
		primaryButton(c, tr(c, "Save")).Disabled(strings.TrimSpace(state.subagent.Description) == "" || !a.subagentSelectionValid()).OnClick(func() {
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
