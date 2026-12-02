package desktop

import (
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// teamTemplateSettingsState owns only the settings page selection and the
// editor draft. The template catalog itself is always read from the core
// snapshot after a typed team.template.* command settles.
type teamTemplateSettingsState struct {
	scope      string
	projectID  string
	loadedKey  string
	loadingKey string
	loading    bool
	errorText  string

	editorOpen  bool
	editorBusy  bool
	editorError string
	editing     bool
	draft       contracts.TeamTemplate
	newMember   contracts.TeamMemberDefinition
	pendingSave *contracts.TeamTemplate

	pendingDelete *contracts.TeamTemplate
}

func (a *App) teamTemplateSettings(c *ui.Context) {
	state := &a.teamTemplatesUI
	if state.scope == "" {
		state.scope = "all"
	}
	if state.projectID == "" {
		state.projectID = a.projectID
	}
	a.requestTeamTemplateList(false)

	ui.Column(c.Key("team-template-settings")).FillWidth().Gap(12).Children(func() {
		ui.Row(c.Key("team-template-toolbar")).FillWidth().Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			a.teamTemplateScopeSelect(c, "team-template-scope", &state.scope, func() {
				if state.scope == "project" && state.projectID == "" {
					state.projectID = a.projectID
				}
				a.requestTeamTemplateList(true)
			})
			if state.scope != "global" && len(a.state.Projects) > 0 {
				a.teamTemplateProjectSelect(c, &state.projectID, func() { a.requestTeamTemplateList(true) })
			}
			ui.Spacer(c).Grow(1)
			textButton(c.Key("team-template-refresh"), tr(c, "Refresh")).Disabled(state.loading).OnClick(func() { a.requestTeamTemplateList(true) })
			primaryButton(c.Key("team-template-new"), tr(c, "New template")).OnClick(func() { a.editTeamTemplate(nil) })
		})
		ui.Text(c, tr(c, "Team templates are saved as Markdown files and can be reused when building a team.")).FillWidth().Wrap().TextColor(a.palette.Muted)
		if state.errorText != "" {
			ui.Text(c, state.errorText).FillWidth().Wrap().TextColor(a.palette.Readable(a.palette.Danger))
		}
		if state.loading {
			ui.Text(c, tr(c, "Loading templates…")).TextColor(a.palette.Muted)
		}
		templates := a.visibleTeamTemplates()
		if len(templates) == 0 && !state.loading {
			ui.Text(c, tr(c, "No team templates")).TextColor(a.palette.Muted)
		}
		for _, template := range templates {
			template := template
			a.teamTemplateSettingsRow(c, template)
		}
	})
	a.teamTemplateEditorDialog(c)
}

func (a *App) teamTemplateScopeSelect(c *ui.Context, key string, value *string, changed func()) {
	options := []settingOption{
		{value: "all", label: "Current project and global"},
		{value: "global", label: "All projects"},
		{value: "project", label: "Selected project"},
	}
	a.teamTemplateOptionSelect(c, key, "Template scope", value, options, changed)
}

func (a *App) teamTemplateProjectSelect(c *ui.Context, value *string, changed func()) {
	options := make([]settingOption, 0, len(a.state.Projects))
	for _, project := range a.state.Projects {
		label := project.Name
		if label == "" {
			label = project.Path
		}
		options = append(options, settingOption{value: project.ID, label: label})
	}
	if len(options) == 0 {
		return
	}
	a.teamTemplateOptionSelect(c, "team-template-project", "Project", value, options, changed)
}

func (a *App) teamTemplateOptionSelect(c *ui.Context, key, label string, value *string, options []settingOption, changed func()) {
	sel := controlSelect(c.Key(key), value)
	display := *value
	for _, option := range options {
		if option.value == display {
			display = option.label
			break
		}
	}
	sel.Trigger.MinWidth(180).Label(tr(c, label)).OnChange(changed).Children(func() {
		ui.Text(c, tr(c, display)).Grow(1).MinWidth(0).SingleLine()
		icon(c, "alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		controlSelectPopup(c, panel).Children(func() {
			for _, option := range options {
				controlSelectItem(c, sel.Item(option.value)).Label(tr(c, label) + " " + option.value).Children(func() {
					ui.Text(c, tr(c, option.label)).Grow(1).SingleLine()
					if option.value == *value {
						icon(c, "check", 13)
					}
				})
			}
		})
	})
}

func (a *App) teamTemplateListRequest() (scope, projectID, key string) {
	state := &a.teamTemplatesUI
	scope = state.scope
	projectID = state.projectID
	if scope == "global" {
		projectID = ""
	} else if scope == "" {
		scope = "all"
	}
	commandScope := scope
	if commandScope == "all" {
		commandScope = ""
	}
	key = commandScope + "|" + projectID
	return commandScope, projectID, key
}

func (a *App) requestTeamTemplateList(force bool) {
	state := &a.teamTemplatesUI
	scope, projectID, key := a.teamTemplateListRequest()
	if !force && (state.loading || state.loadedKey == key) {
		return
	}
	state.loading, state.errorText = true, ""
	state.loadingKey = key
	a.dispatch(contracts.Command{Kind: "team.template.list", SessionID: a.sessionID, ProjectID: projectID, Team: &contracts.TeamCommand{
		SessionID: a.sessionID, ProjectID: projectID, Scope: scope, Action: "list",
	}})
}

func (a *App) visibleTeamTemplates() []contracts.TeamTemplate {
	state := &a.teamTemplatesUI
	result := make([]contracts.TeamTemplate, 0, len(a.state.TeamTemplates))
	for _, template := range a.state.TeamTemplates {
		if state.scope == "global" && template.ProjectID != "" {
			continue
		}
		if state.scope == "project" && template.ProjectID != state.projectID {
			continue
		}
		result = append(result, contracts.CloneTeamTemplate(template))
	}
	slices.SortFunc(result, func(left, right contracts.TeamTemplate) int {
		return strings.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
	})
	return result
}

func (a *App) teamTemplateSettingsRow(c *ui.Context, template contracts.TeamTemplate) {
	detail := tr(c, "All projects")
	if template.ProjectID != "" {
		detail = a.teamTemplateProjectName(template.ProjectID)
	}
	ui.Row(c.Key("team-template-row:"+template.ID)).FillWidth().Gap(8).Padding(10, 4).
		BorderWidth(0, 0, 1, 0).BorderColor(a.palette.Border).AlignItems(ui.Center).Children(func() {
		controlRowButton(c.Key("team-template-open:" + template.ID)).Grow(1).MinWidth(0).Label(tr(c, "Edit") + " " + template.Name).OnClick(func() {
			a.editTeamTemplate(&template)
		}).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, template.Name).SingleLine().FontWeight(500)
				ui.Text(c, detail).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
			})
		})
		textButton(c.Key("team-template-edit:"+template.ID), tr(c, "Edit")).Label(tr(c, "Edit") + " " + template.Name).OnClick(func() {
			a.editTeamTemplate(&template)
		})
		dangerButton(c.Key("team-template-delete:"+template.ID), tr(c, "Remove")).Label(tr(c, "Remove") + " " + template.Name).OnClick(func() {
			clone := contracts.CloneTeamTemplate(template)
			a.teamTemplatesUI.pendingDelete = &clone
			a.confirmSettingsRemoval("team-template", template.ID, template.Name)
		})
	})
}

func (a *App) teamTemplateProjectName(id string) string {
	for _, project := range a.state.Projects {
		if project.ID == id {
			if project.Name != "" {
				return project.Name
			}
			return project.Path
		}
	}
	return id
}

func (a *App) editTeamTemplate(template *contracts.TeamTemplate) {
	state := &a.teamTemplatesUI
	state.editorOpen, state.editorBusy, state.editorError = true, false, ""
	state.newMember = contracts.TeamMemberDefinition{}
	state.editing = template != nil
	if template != nil {
		state.draft = contracts.CloneTeamTemplate(*template)
		return
	}
	scope := state.scope
	if scope == "all" {
		if state.projectID != "" {
			scope = "project"
		} else {
			scope = "global"
		}
	}
	projectID := state.projectID
	if scope == "global" {
		projectID = ""
	}
	state.draft = contracts.TeamTemplate{ID: "", Name: "", Scope: scope, ProjectID: projectID, Members: a.teamDefaultMembers()}
}

func (a *App) teamTemplateEditorDialog(c *ui.Context) {
	state := &a.teamTemplatesUI
	if !state.editorOpen {
		return
	}
	title := "New template"
	if state.editing {
		title = "Edit template"
	}
	a.settingsEditorDialog(c, "team-template-editor-dialog", title, &state.editorOpen, state.editorBusy, 760, state.editorError, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			if state.draft.ID != "" {
				ui.Text(c, tr(c, "Template ID")+": "+state.draft.ID).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
			}
			controlTextInput(c.Key("team-template-name"), &state.draft.Name).Label(tr(c, "Template name")).Placeholder(tr(c, "Template name"))
			controlTextArea(c.Key("team-template-description"), &state.draft.Description).Label(tr(c, "Description")).Placeholder(tr(c, "Description")).Height(76)
			controlTextArea(c.Key("team-template-instructions"), &state.draft.Instructions).Label(tr(c, "Instructions")).Placeholder(tr(c, "Describe how the team should work")).Height(140)
			if state.editing {
				ui.Text(c, tr(c, "Template scope")+": "+a.teamTemplateScopeText(c, state.draft)).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Wrap()
			} else {
				a.teamTemplateScopeSelect(c, "team-template-editor-scope", &state.draft.Scope, func() {
					if state.draft.Scope == "global" {
						state.draft.ProjectID = ""
					} else if state.draft.ProjectID == "" {
						state.draft.ProjectID = a.projectID
					}
				})
				if state.draft.Scope == "project" {
					a.teamTemplateProjectSelect(c, &state.draft.ProjectID, func() {})
				}
			}
			a.teamTemplateMembersEditor(c)
		})
	}, func() {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("team-template-cancel"), tr(c, "Cancel")).OnClick(func() { state.editorOpen = false })
			primaryButton(c.Key("team-template-save"), tr(c, "Save")).Disabled(state.editorBusy || !a.teamTemplateDraftValid()).OnClick(a.saveTeamTemplateSettings)
		})
	})
}

func (a *App) teamTemplateScopeText(c *ui.Context, template contracts.TeamTemplate) string {
	if template.ProjectID == "" {
		return tr(c, "All projects")
	}
	return a.teamTemplateProjectName(template.ProjectID)
}

func (a *App) teamTemplateMembersEditor(c *ui.Context) {
	state := &a.teamTemplatesUI
	ui.Column(c.Key("team-template-members")).FillWidth().Gap(8).Children(func() {
		ui.Text(c, tr(c, "Members")).FontWeight(600)
		for i := range state.draft.Members {
			a.teamTemplateMemberRow(c, i, &state.draft.Members[i])
		}
		ui.Column(c.Key("team-template-member-add")).FillWidth().Padding(8).Gap(8).Radius(8).Border(1, a.palette.Border).Children(func() {
			ui.Text(c, tr(c, "Add a temporary member")).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
			ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
				controlTextInput(c.Key("team-template-new-member-name"), &state.newMember.Name).Label(tr(c, "Name")).Placeholder(tr(c, "Member name")).Grow(1)
				controlTextInput(c.Key("team-template-new-member-role"), &state.newMember.Role).Label(tr(c, "Role")).Placeholder(tr(c, "Role")).Grow(1)
			})
			a.teamMemberProfilePicker(c, "team-template-new-member-profile", &state.newMember.ProfileID)
			textButton(c.Key("team-template-add-member"), tr(c, "Add member")).Disabled(strings.TrimSpace(state.newMember.Name) == "").OnClick(func() {
				member := state.newMember
				member.Name, member.Role = strings.TrimSpace(member.Name), strings.TrimSpace(member.Role)
				if member.ProfileID == "" {
					defaults := a.teamDefaultMembers()
					if len(defaults) > 0 {
						member.ProfileID = defaults[0].ProfileID
					}
				}
				state.draft.Members = append(state.draft.Members, member)
				state.newMember = contracts.TeamMemberDefinition{}
			})
		})
	})
}

func (a *App) teamTemplateMemberRow(c *ui.Context, index int, member *contracts.TeamMemberDefinition) {
	state := &a.teamTemplatesUI
	ui.Column(c.Key(fmt.Sprintf("team-template-member:%d", index))).FillWidth().Padding(8).Gap(8).Radius(8).Border(1, a.palette.Border).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf(tr(c, "Member %d"), index+1)).FontWeight(600).Grow(1)
			inlineIconButton(c.Key(fmt.Sprintf("team-template-remove-member:%d", index)), "close", tr(c, "Remove member")).OnClick(func() {
				state.draft.Members = append(state.draft.Members[:index], state.draft.Members[index+1:]...)
			})
		})
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			controlTextInput(c.Key(fmt.Sprintf("team-template-member-name:%d", index)), &member.Name).Label(tr(c, "Name")).Grow(1)
			controlTextInput(c.Key(fmt.Sprintf("team-template-member-role:%d", index)), &member.Role).Label(tr(c, "Role")).Grow(1)
		})
		a.teamMemberProfilePicker(c, fmt.Sprintf("team-template-member-profile:%d", index), &member.ProfileID)
	})
}

func (a *App) teamTemplateDraftValid() bool {
	state := &a.teamTemplatesUI
	if strings.TrimSpace(state.draft.Name) == "" || len(state.draft.Members) == 0 {
		return false
	}
	if state.draft.Scope == "project" && strings.TrimSpace(state.draft.ProjectID) == "" {
		return false
	}
	seen := make(map[string]bool, len(state.draft.Members))
	for _, member := range state.draft.Members {
		name := strings.TrimSpace(member.Name)
		if name == "" || strings.TrimSpace(member.ProfileID) == "" || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

func (a *App) saveTeamTemplateSettings() {
	state := &a.teamTemplatesUI
	if !a.teamTemplateDraftValid() {
		state.editorError = a.t("Enter a template name and at least one unique member with a profile.")
		return
	}
	template := contracts.CloneTeamTemplate(state.draft)
	template.Name = strings.TrimSpace(template.Name)
	template.Description = strings.TrimSpace(template.Description)
	template.Instructions = strings.TrimSpace(template.Instructions)
	template.Scope = strings.ToLower(strings.TrimSpace(template.Scope))
	if template.Scope == "global" {
		template.ProjectID = ""
	}
	for i := range template.Members {
		template.Members[i].Name = strings.TrimSpace(template.Members[i].Name)
		template.Members[i].Role = strings.TrimSpace(template.Members[i].Role)
		template.Members[i].ProfileID = strings.TrimSpace(template.Members[i].ProfileID)
	}
	state.pendingSave = &template
	state.editorBusy, state.editorError = true, ""
	a.dispatch(contracts.Command{Kind: "team.template.save", SessionID: a.sessionID, ProjectID: template.ProjectID, Team: &contracts.TeamCommand{
		SessionID: a.sessionID, ProjectID: template.ProjectID, Scope: template.Scope, Template: &template, Action: "save",
	}})
}

func (a *App) teamTemplateSettingsCommandFinished(command contracts.Command, err error) {
	state := &a.teamTemplatesUI
	switch command.Kind {
	case "team.template.list":
		if !state.loading {
			return
		}
		commandScope, commandProjectID := "", ""
		if command.Team != nil {
			commandScope, commandProjectID = command.Team.Scope, command.Team.ProjectID
		}
		commandKey := commandScope + "|" + commandProjectID
		if commandKey != state.loadingKey {
			return
		}
		if err != nil {
			state.loading, state.loadedKey, state.errorText = false, commandKey, err.Error()
			return
		}
		state.loading, state.loadedKey, state.errorText = false, commandKey, ""
	case "team.template.save":
		if state.pendingSave == nil {
			return
		}
		if err != nil {
			state.editorBusy, state.editorError, state.pendingSave = false, err.Error(), nil
			return
		}
		template := *state.pendingSave
		state.pendingSave = nil
		state.editorBusy, state.editorOpen = false, false
		if template.Scope == "global" {
			state.scope, state.projectID = "global", ""
		} else {
			state.scope, state.projectID = "project", template.ProjectID
		}
		a.requestTeamTemplateList(true)
	case "team.template.delete":
		if state.pendingDelete == nil {
			return
		}
		if err != nil {
			state.errorText, state.pendingDelete = err.Error(), nil
			return
		}
		state.pendingDelete = nil
		a.requestTeamTemplateList(true)
	}
}
