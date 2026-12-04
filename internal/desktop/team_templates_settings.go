package desktop

import (
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Team definitions remain core-owned; settings display their parsed fields.
type teamTemplateSettingsState struct {
	loadedKey   string
	loadingKey  string
	loading     bool
	errorText   string
	detailsOpen bool
	details     contracts.TeamTemplate
}

func (a *App) teamSettings(c *ui.Context) {
	a.requestTeamTemplateList(false)
	state := &a.teamTemplatesUI
	ui.Column(c.Key("team-template-settings")).FillWidth().Gap(12).Children(func() {
		ui.Row(c.Key("team-template-toolbar")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr(c, "Teams")).FontWeight(600).Basis(160).Grow(1).MinWidth(0).Wrap()
			textButton(c.Key("team-template-compose"), tr(c, "Create team")).
				Shrink(0).OnClick(a.draftGlobalTeamTemplateRequest)
			textButton(c.Key("team-template-refresh"), tr(c, "Refresh")).Disabled(state.loading).OnClick(func() { a.requestTeamTemplateList(true) })
		})
		if state.errorText != "" {
			ui.Text(c, state.errorText).FillWidth().Wrap().TextColor(a.palette.Readable(a.palette.Danger))
		}
		if state.loading {
			ui.Text(c, tr(c, "Loading teams…")).TextColor(a.palette.Muted)
		}
		templates := a.globalTeamTemplates()
		if len(templates) == 0 && !state.loading {
			ui.Text(c, tr(c, "No teams yet")).TextColor(a.palette.Muted)
		}
		for _, template := range templates {
			a.teamTemplateCard(c, template)
		}
	})
	if state.detailsOpen {
		a.teamDetailsDialog(c)
	}
}

func (a *App) draftGlobalTeamTemplateRequest() {
	route := "chat"
	if a.sessionID != "" {
		route += "/" + a.sessionID
	}
	a.navigate(route)

	ref := contracts.PromptReference{Kind: "command", ID: "team-creator", Label: "team-creator"}
	request := ref.Markdown() + " " + a.t("Build a team I can use in any project.")
	if !strings.HasPrefix(a.draft, request) {
		if a.draft == "" {
			a.draft = request + " "
		} else {
			a.draft = request + "\n\n" + a.draft
		}
	}
	a.focusComposer = true
}

func (a *App) requestTeamTemplateList(force bool) {
	state := &a.teamTemplatesUI
	const key = "global|"
	if !force && (state.loading || state.loadedKey == key) {
		return
	}
	state.loading, state.errorText, state.loadingKey = true, "", key
	a.dispatch(contracts.Command{Kind: "team.template.list", SessionID: a.sessionID, Team: &contracts.TeamCommand{
		SessionID: a.sessionID, Scope: "global", Action: "list",
	}})
}

func (a *App) globalTeamTemplates() []contracts.TeamTemplate {
	result := make([]contracts.TeamTemplate, 0, len(a.state.TeamTemplates))
	for _, template := range a.state.TeamTemplates {
		if template.ProjectID == "" {
			result = append(result, contracts.CloneTeamTemplate(template))
		}
	}
	return result
}

func (a *App) teamTemplateCard(c *ui.Context, template contracts.TeamTemplate) {
	controlResourceCard(c.Key("team-template-card:"+template.ID), template.Name).Children(func() {
		ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Basis(192).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
				controlResourceAvatar(c, "bot").AccessHidden(true)
				ui.Text(c, template.Name).Grow(1).MinWidth(0).Wrap().
					FontSize(design.TextSize(c, design.TextXL)).FontWeight(600)
			})
			label := tr(c, "Team details")
			textButton(c.Key("team-details:"+template.ID), label).
				Shrink(0).Label(label + " " + template.Name).OnClick(func() {
				a.teamTemplatesUI.details = template
				a.teamTemplatesUI.detailsOpen = true
			})
		})
		if template.Description != "" {
			ui.Text(c, template.Description).FillWidth().Wrap().TextColor(a.palette.Muted)
		}
		ui.Divider(c)
		a.teamTemplateRoster(c, template)
	})
}

func (a *App) teamTemplateRoster(c *ui.Context, template contracts.TeamTemplate) {
	ui.Row(c).FillWidth().Wrap().Gap(10).AlignItems(ui.Stretch).Children(func() {
		controlResourceMember(c.Key("team-template-lead:"+template.ID), tr(c, "Conversation agent"), tr(c, "Team coordinator")).Basis(220).Grow(1)
		for i, member := range template.Members {
			role := member.Role
			if role == "" {
				role = tr(c, "No role specified")
			}
			key := fmt.Sprintf("team-template-member:%s:%d", template.ID, i)
			controlResourceMember(c.Key(key), member.Name, role).Basis(220).Grow(1)
		}
	})
}

func (a *App) teamDetailsDialog(c *ui.Context) {
	state := &a.teamTemplatesUI
	team := state.details
	a.drawSettingsDialog(c, "team-details-dialog", "Team details", &state.detailsOpen, 720, false, "", func() {
		ui.Text(c, team.Name).FontWeight(600).Wrap()
		if team.Description != "" {
			ui.Text(c, team.Description).FillWidth().Wrap()
		}
		controlResourceMember(c.Key("team-details-lead"), tr(c, "Conversation agent"), tr(c, "Team coordinator"))
		for i, member := range team.Members {
			controlResourceCard(c.Key(fmt.Sprintf("team-details-member:%d", i)), member.Name).Children(func() {
				role := member.Role
				if role == "" {
					role = tr(c, "No role specified")
				}
				controlResourceMember(c, member.Name, role)
				ui.Text(c, tr(c, "Subagent")+": "+member.ProfileID).FillWidth().Wrap()
				if member.Model != "" {
					model := member.Model
					if model == contracts.SubagentInheritModel {
						model = tr(c, "Inherit conversation model")
					}
					ui.Text(c, tr(c, "Model")+": "+model).FillWidth().Wrap()
				}
				if member.Effort != "" {
					ui.Text(c, tr(c, "Reasoning effort")+": "+tr(c, member.Effort)).FillWidth().Wrap()
				}
			})
		}
		if team.Instructions != "" {
			ui.Text(c, tr(c, "Instructions")).FontWeight(600).Role(ui.RoleHeading)
			markdown.View(c.Key("team-details-instructions"), team.Instructions, nil)
		}
	}, nil)
}

func (a *App) teamTemplateSettingsCommandFinished(command contracts.Command, err error) {
	if command.Kind != "team.template.list" {
		return
	}
	state := &a.teamTemplatesUI
	if !state.loading || state.loadingKey != "global|" {
		return
	}
	if err != nil {
		state.loading, state.loadedKey, state.errorText = false, "global|", err.Error()
		return
	}
	state.loading, state.loadedKey, state.errorText = false, "global|", ""
}
