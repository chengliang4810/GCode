package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	style "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type teamTemplateSettingsState struct {
	loadedKey      string
	loading        bool
	busy           bool
	errorText      string
	editing        *ui.Signal[bool]
	deleting       *ui.Signal[bool]
	updates        *ui.Signal[uint64]
	projectScope   bool
	draft          contracts.TeamTemplate
	draftSessionID string
}

func (a *App) teamSettings() {
	s := &a.teamTemplatesUI
	if s.editing == nil {
		s.editing = ui.NewSignal(false)
		s.deleting = ui.NewSignal(false)
		s.updates = ui.NewSignal(uint64(0))
	}
	a.requestTeamTemplateList(false)
	ui.Column().Key("teams-page").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Gap(12), style.Padding(16, 20)).Children(func() {
		ui.Dynamic(func() {
			s.updates.Get()
			a.transcriptUpdates().Get()
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(tr("Teams")).Style(style.FontWeight(600), style.Grow(1))
				textButton(tr("Create team")).Key("team-template-compose").Disabled(s.busy || s.loading).OnClick(func() {
					scope, projectID, sessionID := a.teamCatalogScope()
					s.draftSessionID = sessionID
					s.draft = contracts.TeamTemplate{ID: "team-" + strings.ToLower(rand.Text()), Scope: scope, ProjectID: projectID}
					s.errorText = ""
					s.editing.Set(true)
				})
				textButton(tr("Refresh")).Key("team-template-refresh").Disabled(s.loading || s.busy).OnClick(func() { a.requestTeamTemplateList(true) })
			})
			if a.projectID != "" {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
					textButton(tr("Global")).Key("team-scope-global").Disabled(s.loading || s.busy || !s.projectScope).OnClick(func() { s.projectScope = false; a.requestTeamTemplateList(false); s.refresh() })
					textButton(tr("Current project")).Key("team-scope-project").Disabled(s.loading || s.busy || s.projectScope).OnClick(func() { s.projectScope = true; a.requestTeamTemplateList(false); s.refresh() })
				})
			}
			if s.errorText != "" && !s.editing.Peek() && !s.deleting.Peek() {
				ui.Text(s.errorText).Style(style.Width(style.Fill), style.Wrap(true), style.TextColor(a.palette.Readable(a.palette.Danger)))
			}
			if s.loading {
				ui.Text(tr("Loading teams…")).Style(style.TextColor(a.palette.Muted))
				return
			}
			scope, projectID, sessionID := a.teamCatalogScope()
			ui.ScrollView().Key("team-template-list").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Gap(12)).Children(func() {
				count := 0
				for _, team := range a.state.TeamTemplates {
					if team.ProjectID != projectID || team.Scope != scope {
						continue
					}
					count++
					controlResourceCard(team.Name).Key("team-template-card:" + team.ID).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Text(team.Name).Style(style.FontWeight(600), style.Grow(1), style.Wrap(true))
							textButton(tr("Edit")).Key("team-edit:" + team.ID).Label(tr("Edit") + " " + team.Name).OnClick(func() {
								s.draft = contracts.CloneTeamTemplate(team)
								s.draftSessionID = sessionID
								s.errorText = ""
								s.editing.Set(true)
							})
							textButton(tr("Delete")).Key("team-delete:" + team.ID).Label(tr("Delete") + " " + team.Name).OnClick(func() {
								s.draft = team
								s.draftSessionID = sessionID
								s.errorText = ""
								s.deleting.Set(true)
							})
						})
						if team.Description != "" {
							ui.Text(team.Description).Style(style.Width(style.Fill), style.Wrap(true))
						}
						ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
							for i, member := range team.Members {
								controlResourceMember(member.Name, member.Role, member.Avatar).Key(fmt.Sprintf("team-template-member:%s:%d", team.ID, i)).Style(style.Basis(200), style.Grow(1))
							}
						})
					})
				}
				if count == 0 {
					ui.Text(tr("No teams yet")).Style(style.TextColor(a.palette.Muted))
				}
			})
		})
	})
	a.teamEditor()
	{
		a.drawSettingsDialogContent("team-delete-dialog", func() string { return tr("Delete team") }, s.deleting, 480, s.isBusy, s.errorMessage, func() {
			ui.Text(s.draft.Name).Style(style.Wrap(true))
		}, func() {
			textButton(tr("Delete")).Key("team-delete-confirm").Disabled(s.isBusy).OnClick(func() { a.writeTeamTemplate("delete") })
		})
	}
}

func (a *App) teamCatalogScope() (scope, projectID, sessionID string) {
	if a.teamTemplatesUI.projectScope && a.projectID != "" {
		return "project", a.projectID, a.sessionID
	}
	return "global", "", ""
}

func (a *App) requestTeamTemplateList(force bool) {
	s := &a.teamTemplatesUI
	scope, projectID, sessionID := a.teamCatalogScope()
	key := scope + "|" + projectID + "|" + sessionID
	if s.loading || s.busy || !force && s.loadedKey == key {
		return
	}
	s.loading, s.errorText, s.loadedKey = true, "", key
	s.refresh()
	a.dispatch(contracts.Command{Kind: "team.template.list", Team: &contracts.TeamCommand{
		Scope: scope, ProjectID: projectID, SessionID: sessionID,
	}})
}

func (a *App) teamEditor() {
	s := &a.teamTemplatesUI
	draft := &s.draft
	a.drawSettingsDialogContent("team-editor", func() string { return tr("Edit team") }, s.editing, 700, s.isBusy, s.errorMessage, func() {
		field := func(key, label string, value *string) {
			ui.Text(tr(label)).Style(style.Wrap(true))
			designsystem.TextInput(value).Key(key).Style(style.Width(style.Fill)).Label(tr(label)).Disabled(s.isBusy)
		}
		area := func(key, label string, value *string) {
			ui.Text(tr(label)).Style(style.Wrap(true))
			designsystem.TextArea(value).Key(key).Style(style.Width(style.Fill), style.Height(100)).Label(tr(label)).Disabled(s.isBusy)
		}
		field("team-name", "Team name", &draft.Name)
		field("team-description", "Description", &draft.Description)
		area("team-instructions", "Instructions", &draft.Instructions)
		ui.Dynamic(func() {
			s.updates.Get()
			for i := range draft.Members {
				member := &draft.Members[i]
				controlResourceCard(member.Name).Key(fmt.Sprintf("team-editor-member:%d", i)).Children(func() {
					field(fmt.Sprintf("team-member-name:%d", i), "Member name", &member.Name)
					field(fmt.Sprintf("team-member-role:%d", i), "Role", &member.Role)
					field(fmt.Sprintf("team-member-avatar:%d", i), "Avatar (emoji)", &member.Avatar)
					area(fmt.Sprintf("team-member-prompt:%d", i), "Member prompt", &member.Prompt)
					field("model", "Model", &member.Model)
					field("effort", "Reasoning effort", &member.Effort)
					textButton(tr("Remove member")).Key("remove").Disabled(s.isBusy).OnClick(func() {
						draft.Members = slices.Delete(draft.Members, i, i+1)
						s.refresh()
					})
				})
			}
			textButton(tr("Add member")).Key("team-add-member").Disabled(s.isBusy).OnClick(func() {
				draft.Members = append(draft.Members, contracts.TeamMemberDefinition{})
				s.refresh()
			})
		})
	}, func() {
		textButton(tr("Save")).Key("team-save").Disabled(s.isBusy).OnClick(func() { a.writeTeamTemplate("save") })
	})
}

func (a *App) writeTeamTemplate(action string) {
	s := &a.teamTemplatesUI
	s.busy, s.errorText = true, ""
	s.refresh()
	draft := contracts.CloneTeamTemplate(s.draft)
	a.dispatch(contracts.Command{Kind: "team.template." + action, Team: &contracts.TeamCommand{
		Template: &draft, Scope: draft.Scope, ProjectID: draft.ProjectID, SessionID: s.draftSessionID,
	}})
}

func (a *App) teamTemplateSettingsCommandFinished(command contracts.Command, err error) {
	s := &a.teamTemplatesUI
	switch command.Kind {
	case "team.template.list":
		s.loading = false
	case "team.template.save", "team.template.delete":
		s.busy = false
		if err == nil {
			s.editing.Set(false)
			s.deleting.Set(false)
		}
	default:
		return
	}
	if err != nil {
		s.errorText = err.Error()
	}
	s.refresh()
}

func (s *teamTemplateSettingsState) refresh() {
	if s.updates != nil {
		s.updates.Set(s.updates.Peek() + 1)
	}
}
func (s *teamTemplateSettingsState) isBusy() bool         { s.updates.Get(); return s.busy }
func (s *teamTemplateSettingsState) errorMessage() string { s.updates.Get(); return s.errorText }
