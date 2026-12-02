package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// teamTemplateSettingsState owns only the catalog request state. Templates
// remain core-owned files; this page deliberately exposes them read-only.
type teamTemplateSettingsState struct {
	loadedKey  string
	loadingKey string
	loading    bool
	errorText  string
}

func (a *App) teamTemplateSettings(c *ui.Context) {
	a.requestTeamTemplateList(false)
	state := &a.teamTemplatesUI
	ui.Column(c.Key("team-template-settings")).FillWidth().Gap(12).Children(func() {
		ui.Row(c.Key("team-template-toolbar")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr(c, "Global team templates")).FontWeight(600).Basis(160).Grow(1).MinWidth(0).Wrap()
			textButton(c.Key("team-template-compose"), tr(c, "Draft template request")).
				Shrink(0).OnClick(a.draftGlobalTeamTemplateRequest)
			textButton(c.Key("team-template-refresh"), tr(c, "Refresh")).Disabled(state.loading).OnClick(func() { a.requestTeamTemplateList(true) })
		})
		if state.errorText != "" {
			ui.Text(c, state.errorText).FillWidth().Wrap().TextColor(a.palette.Readable(a.palette.Danger))
		}
		if state.loading {
			ui.Text(c, tr(c, "Loading templates…")).TextColor(a.palette.Muted)
		}
		templates := a.globalTeamTemplates()
		if len(templates) == 0 && !state.loading {
			ui.Text(c, tr(c, "No team templates")).TextColor(a.palette.Muted)
		}
		for _, template := range templates {
			a.teamTemplateCard(c, template)
		}
	})
}

func (a *App) draftGlobalTeamTemplateRequest() {
	route := "chat"
	if a.sessionID != "" {
		route += "/" + a.sessionID
	}
	a.navigate(route)

	ref := contracts.PromptReference{Kind: "command", ID: "team-creator", Label: "team-creator"}
	request := ref.Markdown() + " " + a.t("Create or update a global team template.")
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
			if a.canOpenTeamTemplateFile() {
				label := tr(c, "Open file")
				textButton(c.Key("team-template-open-file:"+template.ID), label).
					Shrink(0).Label(label + " " + template.Name).
					OnClick(func() { a.openGlobalTeamTemplateFile(template) })
			}
		})
		if template.Description != "" {
			ui.Text(c, template.Description).FillWidth().Wrap().TextColor(a.palette.Muted)
		}
		ui.Divider(c)
		a.teamTemplateRoster(c, template)
	})
}

func (a *App) teamTemplateRoster(c *ui.Context, template contracts.TeamTemplate) {
	if len(template.Members) == 0 {
		ui.Text(c, tr(c, "No members yet")).TextColor(a.palette.Muted)
		return
	}
	ui.Text(c, fmt.Sprintf(tr(c, "%d members"), len(template.Members))).FontWeight(500)
	ui.Row(c).FillWidth().Wrap().Gap(10).AlignItems(ui.Stretch).Children(func() {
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

func (a *App) canOpenTeamTemplateFile() bool {
	return a.state.Runtime == nil || !a.state.Runtime.Remote
}

func (a *App) openGlobalTeamTemplateFile(template contracts.TeamTemplate) {
	if a.state.Runtime == nil || strings.TrimSpace(a.state.Runtime.ConfigDirectory) == "" {
		a.teamTemplatesUI.errorText = a.t("Template file path is unavailable")
		return
	}
	if template.ID == "" || filepath.Base(template.ID) != template.ID || strings.ContainsAny(template.ID, `/\\`) {
		a.teamTemplatesUI.errorText = a.t("Invalid team template ID")
		return
	}
	filePath := filepath.Join(a.state.Runtime.ConfigDirectory, "teams", template.ID+".md")
	a.teamTemplatesUI.errorText = ""
	a.backgroundTask(func() func() {
		err := error(nil)
		if _, statErr := os.Stat(filePath); statErr != nil {
			err = statErr
		} else {
			err = mygo.Shell.OpenPath(filePath)
		}
		return func() {
			if err != nil {
				a.teamTemplatesUI.errorText = err.Error()
			}
		}
	})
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
