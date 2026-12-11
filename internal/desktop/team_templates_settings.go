package desktop

import (
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Team definitions remain core-owned; settings display their parsed fields.
type teamTemplateSettingsState struct {
	loadedKey   string
	loadingKey  string
	loading     bool
	errorText   string
	detailsOpen *ui.Signal[bool]
	updates     *ui.Signal[uint64]
	details     contracts.TeamTemplate
}

func (state *teamTemplateSettingsState) detailsVisibility() *ui.Signal[bool] {
	if state.detailsOpen == nil {
		state.detailsOpen = ui.NewSignal(false)
	}
	return state.detailsOpen
}

func (state *teamTemplateSettingsState) changes() *ui.Signal[uint64] {
	if state.updates == nil {
		state.updates = ui.NewSignal(uint64(0))
	}
	return state.updates
}

func (state *teamTemplateSettingsState) publish() {
	state.changes().Update(func(revision uint64) uint64 { return revision + 1 })
}

func (a *App) teamSettings() {
	a.requestTeamTemplateList(false)
	state := &a.teamTemplatesUI
	ui.Column().Key("team-template-settings").Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Row().Key("team-template-toolbar").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(tr("Teams")).Style(s.FontWeight(600), s.Basis(160), s.Grow(1), s.MinWidth(0))
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Create team")).
				Style(s.NoShrink(true)).OnClick(a.draftGlobalTeamTemplateRequest)
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Refresh")).Disabled(func() bool { state.changes().Get(); return state.loading }).OnClick(func() { a.requestTeamTemplateList(true) })
		})
		ui.Dynamic(func() {
			state.changes().Get()
			a.transcriptUpdates().Get()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state.errorText != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(state.errorText).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state.loading {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Loading teams…")).Style(s.TextColor(a.palette.Muted))
			}
			templates := a.globalTeamTemplates()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(templates) == 0 && !state.loading {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("No teams yet")).Style(s.TextColor(a.palette.Muted))
			}
			for _, template := range templates {
				a.teamTemplateCard(template)
			}
		})
	})
	a.teamDetailsDialog()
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
	state.publish()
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

func (a *App) teamTemplateCard(template contracts.TeamTemplate) {
	// TODO(mygo 1.0): controlResourceCard no longer takes a context: give the key to the element it makes with .Key
	controlResourceCard(template.Name).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Basis(192), s.Grow(1), s.MinWidth(0), s.Gap(10), s.Align(s.Center)).Children(func() {
				controlResourceAvatar("bot").AccessHidden(true)
				ui.Text(template.Name).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(600))
			})
			label := tr("Team details")
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(label).
				Style(s.NoShrink(true)).Label(label + " " + template.Name).OnClick(func() {
				a.teamTemplatesUI.details = template
				a.teamTemplatesUI.detailsVisibility().Set(true)
			})
		})
		if template.Description != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(template.Description).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
		}
		ui.Divider()
		a.teamTemplateRoster(template)
	})
}

func (a *App) teamTemplateRoster(template contracts.TeamTemplate) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10), s.Align(s.Stretch)).Children(func() {
		// TODO(mygo 1.0): controlResourceMember no longer takes a context: give the key to the element it makes with .Key
		controlResourceMember(tr("Conversation agent"), tr("Team coordinator")).Style(s.Basis(220), s.Grow(1))
		for i, member := range template.Members {
			role := member.Role
			if role == "" {
				role = tr("No role specified")
			}
			key := fmt.Sprintf("team-template-member:%s:%d", template.ID, i)
			// TODO(mygo 1.0): controlResourceMember no longer takes a context: give the key to the element it makes with .Key
			controlResourceMember(member.Name, role).Key(key).Style(s.Basis(220), s.Grow(1))
		}
	})
}

func (a *App) teamDetailsDialog() {
	state := &a.teamTemplatesUI
	a.drawSettingsDialogSignal("team-details-dialog", "Team details", state.detailsVisibility(), 720, false, "", func() {
		team := state.details
		ui.Text(team.Name).Style(s.FontWeight(600))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if team.Description != "" {
			ui.Text(team.Description).Style(s.Width(s.Fill))
		}
		// TODO(mygo 1.0): controlResourceMember no longer takes a context: give the key to the element it makes with .Key
		controlResourceMember(tr("Conversation agent"), tr("Team coordinator"))
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, member := range team.Members {
			// TODO(mygo 1.0): controlResourceCard no longer takes a context: give the key to the element it makes with .Key
			controlResourceCard(member.Name).Key(fmt.Sprintf("team-details-member:%d", i)).Children(func() {
				role := member.Role
				if role == "" {
					role = tr("No role specified")
				}
				controlResourceMember(member.Name, role)
				ui.Text(tr("Subagent") + ": " + member.ProfileID).Style(s.Width(s.Fill))
				if member.Model != "" {
					model := member.Model
					if model == contracts.SubagentInheritModel {
						model = tr("Inherit conversation model")
					}
					ui.Text(tr("Model") + ": " + model).Style(s.Width(s.Fill))
				}
				if member.Effort != "" {
					ui.Text(tr("Reasoning effort") + ": " + tr(member.Effort)).Style(s.Width(s.Fill))
				}
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if team.Instructions != "" {
			ui.Text(tr("Instructions")).Style(s.FontWeight(600)).Role(ui.RoleHeading)
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			markdown.View(team.Instructions, nil).Key("team-details-instructions")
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
	defer state.publish()
	if err != nil {
		state.loading, state.loadedKey, state.errorText = false, "global|", err.Error()
		return
	}
	state.loading, state.loadedKey, state.errorText = false, "global|", ""
}
