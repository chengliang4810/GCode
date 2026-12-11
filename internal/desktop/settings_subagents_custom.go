package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var customSubagentTools = []string{"Read", "ListDirectory", "Glob", "Grep", "Bash", "Write", "Edit", "AskUserQuestion"}

func (a *App) customSubagentToolbar() func() string {
	query := a.capabilityQuery("Subagents")
	search := ui.NewSignal(*query)
	busy := func() bool {
		a.runtimeUI.subagentUpdates().Get()
		return a.runtimeUI.subagentPendingID != ""
	}
	ui.Row().Key("custom-subagent-toolbar").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Grow(1), s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(tr(globalAgentLabels.load)).Style(s.SingleLine(true), s.NoShrink(true))
			ui.DynamicOn(func() bool {
				a.transcriptUpdates().Get()
				return a.state.UserResources.GlobalAgents.Disabled
			}, func(disabled bool) {
				a.globalResourceLoadSwitch(contracts.GlobalResourceState{Disabled: disabled}, globalAgentLabels)
			})
		})
		input := designsystem.TextInputSignal(search).Placeholder(tr("Search"))
		input.OnChange(func() { *query = search.Peek() })
		input.Element.Key("resource-search-Subagents").Style(s.Width(220), s.MinWidth(120)).Label(tr("Search Subagents"))
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("refresh", tr("Refresh")).Disabled(busy).
			OnClick(func() { a.dispatch(contracts.Command{Kind: "resource.refresh"}) })
		// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
		buttonWithIcon(tr("Add subagent"), "plus", designsystem.ButtonPrimary).
			Disabled(busy).OnClick(func() { a.editSubagent(nil) })
	})
	state := &a.runtimeUI
	ui.Dynamic(func() {
		state.subagentUpdates().Get()
		if !state.subagentVisibility().Get() && state.subagentError != "" {
			a.settingsInlineError("subagent-settings-error", state.subagentError, 126)
		}
	})
	return func() string { return strings.ToLower(strings.TrimSpace(search.Get())) }
}

func (a *App) customSubagentModelLabel(profile contracts.SubagentProfile) string {
	if profile.Model == nil || profile.Model.ModelID == contracts.SubagentInheritModel {
		return a.t("Inherit conversation model")
	}
	if candidate := a.subagentModelByID(profile.Model.ModelID); candidate.ID != "" {
		label := a.runtimeModelLabel(candidate)
		if profile.Model.Reasoning != "" {
			label += ", " + a.t(profile.Model.Reasoning)
		}
		return label
	}
	return a.t("Unavailable") + ", " + profile.Model.ModelID
}

func (a *App) customSubagentList(query string) int {
	var profiles []contracts.SubagentProfile
	for _, profile := range a.state.Settings.Subagents {
		if !contracts.IsBuiltinSubagent(profile.ID) && !contracts.IsFileSubagentProfile(profile) && matchesResource(query, profile.Name, profile.Description,
			a.customSubagentModelLabel(profile), strings.Join(profile.Tools, " ")) {
			profiles = append(profiles, profile)
		}
	}
	for _, profile := range profiles {
		a.customSubagentRow(profile)
	}
	return len(profiles)
}

func (a *App) customSubagentRow(profile contracts.SubagentProfile) {
	busy := a.runtimeUI.subagentPendingID != ""
	designsystem.ResourceListRow(a.palette.Border).Key("subagent-row-" + profile.ID).
		Label(tr("Custom subagent") + " " + profile.ID).Disabled(busy).
		OnClick(func() { a.editSubagent(&profile) }).Children(func() {
		// TODO(mygo 1.0): controlResourceAvatar no longer takes a context: give the key to the element it makes with .Key
		controlResourceAvatar("bot")
		designsystem.RowButton().Key("subagent-edit-"+profile.ID).Style(s.Grow(1), s.MinWidth(0)).
			Label(tr("Edit subagent") + " " + profile.Name).OnClick(func() { a.editSubagent(&profile) }).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(profile.Name).Style(s.MinWidth(0), s.SingleLine(true), s.FontWeight(500))
					controlResourceBadge(tr("Custom"))
					controlResourceBadge(a.customSubagentModelLabel(profile))
					tools := tr("All default tools")
					if len(profile.Tools) > 0 {
						tools = fmt.Sprintf(tr("%d tools"), len(profile.Tools))
					}
					controlResourceBadge(tools).Tooltip(strings.Join(profile.Tools, ", "))
				})
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(profile.Description).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			})
		})
		enabled := !profile.Disabled
		// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
		a.controlSwitch(&enabled, tr("Enable")+" "+profile.Name, busy, func(value bool) {
			profile.Disabled = !value
			a.storeSubagentProfile(profile)
			a.startSubagentSave(profile.ID, false)
		})
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("trash-bin-minimalistic", tr("Remove subagent")+" "+profile.Name).
			OnClick(func() { a.confirmSettingsRemoval("subagent", profile.ID, profile.Name) })
	})
}

func (a *App) customSubagentField(label, key string, draw func()) {
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
		ui.Text(tr(label)).Style(s.FontWeight(500), s.FontSize(design.TextSize(design.TextBase)), s.FixedLineHeight(design.TextSize(design.TextBase)*1.5))
		draw()
		ui.Dynamic(func() {
			a.runtimeUI.subagentUpdates().Get()
			message := a.runtimeUI.subagentFieldErrors[key]
			if key == "model" && !a.subagentSelectionValid() {
				message = "The configured model or reasoning level is unavailable."
			}
			if message != "" {
				ui.Text(tr(message)).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
			}
		})
	})
}

func (a *App) customSubagentForm() {
	state := &a.runtimeUI
	busy := func() bool {
		state.subagentUpdates().Get()
		return state.subagentPendingID != ""
	}
	a.settingsCard(func() {
		ui.Column().Key("custom-subagent-form").Style(s.Width(s.Fill), s.Padding(16), s.Gap(18)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(18)).Disabled(busy).Children(func() {
				// The top row contains identity and execution settings. Flex wrapping
				// follows the available content width, including the settings sidebar.
				ui.Row().Key("subagent-identity-fields").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(16), s.Align(s.Start)).Children(func() {
					ui.Column().Style(s.Basis(220), s.Grow(1), s.MinWidth(180)).Children(func() {
						a.customSubagentField("Name", "name", func() {
							input := designsystem.TextInput(&state.subagent.Name).Placeholder(tr("Name")).OnChange(func() {
								delete(state.subagentFieldErrors, "name")
								state.refreshSubagent()
							})
							input.Element.Key("subagent-name").Style(s.Width(s.Fill)).Label(tr("Subagent name"))
						})
					})
					ui.Column().Style(s.Basis(320), s.Grow(2), s.MinWidth(180)).Children(func() {
						a.customSubagentField("Model", "model", func() {
							ui.Row().Key("subagent-execution-fields").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
								ui.Column().Style(s.Basis(200), s.Grow(1), s.MinWidth(124)).Children(func() { a.subagentModelPicker() })
								ui.DynamicOn(func() string {
									state.subagentUpdates().Get()
									return state.subagentModel
								}, func(string) { a.customSubagentReasoning() })
							})
						})
					})
				})
				a.customSubagentField("Description", "description", func() {
					input := designsystem.TextInput(&state.subagent.Description).Placeholder(tr("Subagent description")).OnChange(func() {
						delete(state.subagentFieldErrors, "description")
						state.refreshSubagent()
					})
					input.Element.Key("subagent-description").Style(s.Width(s.Fill)).Label(tr("Subagent description"))
				})
				a.customSubagentField("Available tools", "tools", func() { a.customSubagentToolPicker() })
				a.customSubagentField("System prompt", "prompt", func() {
					input := designsystem.TextArea(&state.subagent.Prompt).Placeholder(tr("Subagent prompt")).OnChange(func() {
						delete(state.subagentFieldErrors, "prompt")
						state.refreshSubagent()
					})
					input.Element.Key("subagent-prompt").Style(s.Width(s.Fill), s.Height(140)).Label(tr("Subagent prompt"))
				})
				ui.Row().Key("subagent-project-instructions").Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text(tr("Use project instructions")).Style(s.Grow(1))
					useProject := !state.subagent.SkipProjectInstructions
					// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
					a.controlSwitch(&useProject, tr("Use project instructions"), false, func(value bool) {
						state.subagent.SkipProjectInstructions = !value
					})
				})
			})
		})
	})
}

func (a *App) customSubagentReasoning() {
	state := &a.runtimeUI
	// Inherited selections carry the parent model and reasoning together.
	if state.subagentModel == "" {
		return
	}
	a.renderSubagentReasoning(a.subagentSelectedModel(), &state.subagentReasoning, "", 0, func() {
		delete(state.subagentFieldErrors, "model")
		state.refreshSubagent()
	})
}

func (a *App) renderSubagentReasoning(selected contracts.Model, reasoning *string, name string, width float32, changed func()) {
	levels := selected.ReasoningLevels
	if len(levels) == 0 {
		if width > 0 {
			sel := designsystem.SelectButton()
			sel.Key("subagent-reasoning").Style(s.Width(width)).Disabled(true).Label(tr("Subagent reasoning level") + " " + name).Value(tr("Unavailable")).Children(func() {
				ui.Text("—").Style(s.Grow(1))
				icon("alt-arrow-down", 13)
			})
		}
		return
	}
	choice := ui.NewSignal(*reasoning)
	sel := designsystem.SelectSignal(choice)
	sel.Trigger.Key("subagent-reasoning")
	if width > 0 {
		sel.Trigger.Style(s.Width(width))
	}
	if contracts.IsVirtualModel(selected.ID) {
		levels = append([]string{""}, levels...)
	}
	unavailable := func() bool { return !slices.Contains(levels, choice.Get()) }
	shown := func() string {
		if level := choice.Get(); level != "" {
			return tr(level)
		}
		return tr("Default")
	}
	value := func() string {
		if unavailable() {
			return strings.TrimSpace(tr("Unavailable") + " " + shown())
		}
		return shown()
	}
	sel.Trigger.Label(strings.TrimSpace(tr("Subagent reasoning level") + " " + name)).Value(value).OnChange(func() {
		*reasoning = choice.Peek()
		changed()
	}).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Show(unavailable, func() { ui.Text(tr("Unavailable")).Style(s.NoShrink(true)) })
			ui.Text(shown).Style(s.MinWidth(0), s.SingleLine(true))
		})
		icon("alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel).Children(func() {
			for _, level := range levels {
				text := tr(level)
				if level == "" {
					text = tr("Default")
				}
				designsystem.SelectItem(sel.Item(level)).Label(tr("Subagent reasoning level") + " " + text).Children(func() {
					ui.Text(text)
				})
			}
		})
	})
}

func (a *App) customSubagentToolPicker() {
	state := &a.runtimeUI
	mode := "all"
	if state.subagentToolsCustom {
		mode = "custom"
	}
	choice := ui.NewSignal(mode)
	sel := designsystem.SelectSignal(choice)
	shown := func() string {
		if choice.Get() == "custom" {
			return tr("Custom tools")
		}
		return tr("All default tools")
	}
	sel.Trigger.Key("subagent-tools-mode").Label(tr("Tool access")).Value(shown).OnChange(func() {
		delete(state.subagentFieldErrors, "tools")
		state.subagentToolsCustom = choice.Peek() == "custom"
		if state.subagentToolsCustom && len(state.subagent.Tools) == 0 {
			state.subagent.Tools = slices.Clone(customSubagentTools)
		}
		state.refreshSubagent()
	}).Children(func() {
		ui.Text(shown).Style(s.Grow(1))
		icon("alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel).Children(func() {
			for _, option := range []struct{ value, label string }{{"all", "All default tools"}, {"custom", "Custom tools"}} {
				designsystem.SelectItem(sel.Item(option.value)).Label(tr(option.label)).Children(func() { ui.Text(tr(option.label)) })
			}
		})
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	ui.Show(func() bool { return choice.Get() == "custom" }, func() {
		ui.Row().Key("subagent-custom-tools").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10)).Children(func() {
			for _, name := range customSubagentTools {
				enabled := slices.Contains(state.subagent.Tools, name)
				designsystem.Checkbox(&enabled, name).Key("subagent-tool-" + name).Style(s.Width(148)).
					Label(tr("Available tools") + " " + name).OnChange(func() {
					defer state.refreshSubagent()
					delete(state.subagentFieldErrors, "tools")
					if enabled {
						if !slices.Contains(state.subagent.Tools, name) {
							state.subagent.Tools = append(state.subagent.Tools, name)
						}
					} else {
						state.subagent.Tools = slices.DeleteFunc(state.subagent.Tools, func(value string) bool { return value == name })
					}
				})
			}
		})
	})
}

func (a *App) saveCustomSubagent() {
	state := &a.runtimeUI
	defer state.refreshSubagent()
	if state.subagentPendingID != "" {
		return
	}
	state.subagentError = ""
	state.subagentFieldErrors = map[string]string{}
	profile := contracts.CloneSubagentProfiles([]contracts.SubagentProfile{state.subagent})[0]
	profile.Name, profile.Description, profile.Prompt = strings.TrimSpace(profile.Name), strings.TrimSpace(profile.Description), strings.TrimSpace(profile.Prompt)
	for _, field := range []struct{ key, value, message string }{
		{"name", profile.Name, "Enter a subagent name."},
		{"description", profile.Description, "Enter a subagent description."},
		{"prompt", profile.Prompt, "Enter a system prompt."},
	} {
		if field.value == "" {
			state.subagentFieldErrors[field.key] = field.message
		}
	}
	if !a.subagentSelectionValid() {
		state.subagentFieldErrors["model"] = "The configured model or reasoning level is unavailable."
	}
	profile.Model = nil
	if state.subagentModel != "" {
		profile.Model = &contracts.ModelSelection{ModelID: state.subagentModel, Reasoning: state.subagentReasoning}
	}
	if !state.subagentToolsCustom {
		profile.Tools = nil
	} else if len(profile.Tools) == 0 {
		state.subagentFieldErrors["tools"] = "Select at least one tool."
	}
	if len(state.subagentFieldErrors) > 0 {
		return
	}
	if err := contracts.ValidateSubagentProfiles([]contracts.SubagentProfile{profile}); err != nil {
		state.subagentError = err.Error()
		return
	}
	a.storeSubagentProfile(profile)
	a.startSubagentSave(profile.ID, true)
}

func (a *App) startSubagentSave(profileID string, closeAfter bool) {
	state := &a.runtimeUI
	state.subagentError = ""
	state.subagentPendingID, state.subagentPendingProfile = "subagent-save-"+rand.Text(), profileID
	state.subagentCloseAfterSave = closeAfter
	state.refreshSubagent()
	a.saveSettingsWithID(state.subagentPendingID)
}

func (a *App) subagentCommandFinished(command contracts.Command, err error) bool {
	state := &a.runtimeUI
	if command.Kind != "settings.update" || command.ID == "" || command.ID != state.subagentPendingID {
		return false
	}
	defer state.refreshSubagent()
	profileID, closeAfter := state.subagentPendingProfile, state.subagentCloseAfterSave
	state.subagentPendingID, state.subagentPendingProfile, state.subagentCloseAfterSave = "", "", false
	if err != nil {
		state.subagentError = err.Error()
		return true
	}
	state.subagentError = ""
	if closeAfter && state.subagent.ID == profileID {
		state.subagentVisibility().Set(false)
	}
	return false
}

func (a *App) customSubagentActions() {
	state := &a.runtimeUI
	busy := func() bool {
		state.subagentUpdates().Get()
		return state.subagentPendingID != ""
	}
	ui.Row().Key("subagent-form-actions").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		if state.subagentExisting {
			// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
			buttonWithIcon(tr("Remove"), "trash-bin-minimalistic", designsystem.ButtonDanger).
				Label(tr("Remove subagent") + " " + state.subagent.Name).Disabled(busy).
				OnClick(func() { a.confirmSettingsRemoval("subagent", state.subagent.ID, state.subagent.Name) })
		}
		ui.Spacer()
		caption := func() string {
			if busy() {
				return tr("Saving…")
			}
			return tr("Save")
		}
		// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
		designsystem.Button(tr("Save"), designsystem.ButtonPrimary).Disabled(busy).OnClick(a.saveCustomSubagent).Children(func() {
			ui.Text(caption).Style(s.SingleLine(true))
		})
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Cancel")).Disabled(busy).OnClick(func() { state.subagentVisibility().Set(false) })
	})
}
