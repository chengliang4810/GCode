package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/ui"
)

// teamUIState contains only drafts and navigation state. Team runs and
// templates remain owned by the core snapshot, so a reconnect cannot leave a
// second, stale copy in the desktop client.
type teamUIState struct {
	open            bool
	name            string
	goal            string
	instructions    string
	scope           string
	templateID      string
	members         []contracts.TeamMemberDefinition
	newMember       contracts.TeamMemberDefinition
	saveTemplate    bool
	saving          bool
	pendingTemplate *contracts.TeamTemplate
	pendingCreate   *contracts.TeamCommand
	errorText       string
	messageDraft    string
	directTo        string
	taskTitle       string
	taskDescription string
	taskOwner       string
	resolveOpen     bool
	resolveTeamID   string
	resolveMemberID string
	resolveAction   string
	resolveText     string
}

func (a *App) teamRun(id string) (contracts.TeamRun, bool) {
	for _, run := range a.state.TeamRuns {
		if run.ID == id {
			return run, true
		}
	}
	return contracts.TeamRun{}, false
}

func (a *App) teamForSession(sessionID string) (contracts.TeamRun, bool) {
	if sessionID == "" {
		return contracts.TeamRun{}, false
	}
	for i := len(a.state.TeamRuns) - 1; i >= 0; i-- {
		run := a.state.TeamRuns[i]
		if run.SessionID == sessionID {
			return run, true
		}
	}
	return contracts.TeamRun{}, false
}

func (a *App) teamForMemberSession(sessionID string) (contracts.TeamRun, bool) {
	if sessionID == "" {
		return contracts.TeamRun{}, false
	}
	for _, run := range a.state.TeamRuns {
		for _, member := range run.Members {
			if member.SessionID == sessionID {
				return run, true
			}
		}
	}
	return contracts.TeamRun{}, false
}

func teamStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active", "running":
		return "Running"
	case "paused", "pause":
		return "Paused"
	case "finished", "completed", "complete":
		return "Finished"
	case "ended", "stopped", "cancelled":
		return "Ended"
	default:
		if status == "" {
			return "Pending"
		}
		return status
	}
}

func teamNeedsReview(reason string) bool {
	return strings.HasPrefix(strings.TrimSpace(reason), "Lead tool needs review:")
}

func teamReasonLabel(c *ui.Context, reason string) string {
	if strings.EqualFold(strings.TrimSpace(reason), "host-restarted") {
		return tr(c, "Host restarted; team is ready to continue")
	}
	return reason
}

func teamStatusColor(p design.Tokens, status string) ui.Color {
	switch teamStatusLabel(status) {
	case "Running":
		return p.Accent
	case "Paused":
		return p.Warning
	case "Finished":
		return p.Success
	case "Awaiting input":
		return p.Warning
	case "Completed":
		return p.Success
	case "Failed":
		return p.Danger
	case "Blocked":
		return p.Warning
	case "Ended":
		return p.Muted
	default:
		return p.Muted
	}
}

func teamMemberStatus(member contracts.TeamMember) string {
	switch strings.ToLower(strings.TrimSpace(member.Status)) {
	case "", "idle", "pending", "queued":
		return "Pending"
	case "active", "running", "working":
		return "Running"
	case "waiting", "awaiting", "awaitinginput", "awaiting_input":
		return "Awaiting input"
	case "blocked":
		return "Blocked"
	case "completed", "finished", "done":
		return "Completed"
	case "failed", "error", "errored":
		return "Failed"
	case "stopped", "ended", "cancelled":
		return "Stopped"
	default:
		return member.Status
	}
}

func teamMemberNeedsReview(member contracts.TeamMember) bool {
	return strings.Contains(strings.ToLower(member.Reason), "needs review:")
}

func teamCanMutate(run contracts.TeamRun) bool {
	status := teamStatusLabel(run.Status)
	return status == "Running" || status == "Paused"
}

func teamTaskStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active", "running", "working":
		return "Running"
	case "completed", "finished", "done":
		return "Completed"
	case "failed", "error", "errored":
		return "Failed"
	case "blocked":
		return "Blocked"
	default:
		if status == "" || status == "pending" || status == "queued" {
			return "Pending"
		}
		return status
	}
}

func (a *App) teamTemplatesForProject() []contracts.TeamTemplate {
	result := make([]contracts.TeamTemplate, 0, len(a.state.TeamTemplates))
	for _, template := range a.state.TeamTemplates {
		if template.ProjectID != "" && template.ProjectID != a.projectID {
			continue
		}
		result = append(result, contracts.CloneTeamTemplate(template))
	}
	return result
}

func (a *App) teamDefaultMembers() []contracts.TeamMemberDefinition {
	profiles := contracts.EffectiveSubagentProfiles(a.state.Settings.Subagents)
	profileID := "general-purpose"
	if len(profiles) > 0 {
		profileID = profiles[0].ID
	}
	return []contracts.TeamMemberDefinition{{Name: "Researcher", Role: "Research", ProfileID: profileID}}
}

func (a *App) openTeamSetup() {
	if a.sessionID == "" {
		return
	}
	goal := a.currentSession().Title
	a.teamUI = teamUIState{open: true, name: a.t("New team"), goal: goal, instructions: goal, scope: "project", members: a.teamDefaultMembers()}
	a.dispatch(contracts.Command{Kind: "team.template.list", SessionID: a.sessionID, ProjectID: a.projectID, Team: &contracts.TeamCommand{
		SessionID: a.sessionID, ProjectID: a.projectID, Scope: "", Action: "list",
	}})
	if templates := a.teamTemplatesForProject(); len(templates) > 0 {
		template := templates[0]
		a.teamUI.templateID = template.ID
		a.teamUI.name = template.Name
		a.teamUI.goal = template.Description
		a.teamUI.instructions = template.Instructions
		if a.teamUI.instructions == "" {
			a.teamUI.instructions = template.Description
		}
		a.teamUI.members = slices.Clone(template.Members)
		if len(a.teamUI.members) == 0 {
			a.teamUI.members = a.teamDefaultMembers()
		}
	}
}

func (a *App) applyTeamTemplate(id string) {
	for _, template := range a.teamTemplatesForProject() {
		if template.ID != id {
			continue
		}
		a.teamUI.name = template.Name
		a.teamUI.goal = template.Description
		a.teamUI.instructions = template.Instructions
		if a.teamUI.instructions == "" {
			a.teamUI.instructions = template.Description
		}
		a.teamUI.scope = template.Scope
		if a.teamUI.scope == "" {
			a.teamUI.scope = "project"
		}
		a.teamUI.members = slices.Clone(template.Members)
		if len(a.teamUI.members) == 0 {
			a.teamUI.members = a.teamDefaultMembers()
		}
		return
	}
}

func (a *App) teamProfileOptions() []settingOption {
	options := []settingOption{{value: "", label: "Use conversation model"}}
	for _, profile := range contracts.EffectiveSubagentProfiles(a.state.Settings.Subagents) {
		if profile.Disabled {
			continue
		}
		name := profile.Name
		if name == "" {
			name = profile.ID
		}
		options = append(options, settingOption{value: profile.ID, label: name})
	}
	return options
}

func (a *App) teamMemberProfilePicker(c *ui.Context, key string, value *string) {
	a.resourceSelect(c, key, "Member profile", value, a.teamProfileOptions())
}

func (a *App) teamComposerCard(c *ui.Context) {
	if a.sessionID == "" {
		return
	}
	run, ok := a.teamForSession(a.sessionID)
	if !ok || teamStatusLabel(run.Status) == "Finished" || teamStatusLabel(run.Status) == "Ended" {
		prompt := "Delegate this conversation to a team"
		button := "Build team"
		if ok {
			prompt = "Start another team for this conversation"
			button = "Build another team"
		}
		ui.Row(c.Key("team-setup-prompt")).FillWidth().Margin(0, 0, 8, 0).Padding(8, 12).
			Radius(9).Border(1, a.palette.Border).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Box(c).Size(22, 22).Radius(7).Background(a.palette.Accent.Alpha(.12)).Center().Children(func() { icon(c, "bot", 14) })
			ui.Text(c, tr(c, prompt)).Grow(1).MinWidth(0).SingleLine()
			textButton(c.Key("team-setup-open"), tr(c, button)).OnClick(a.openTeamSetup)
		})
		return
	}
	// A running team's card is anchored to the user message that created it;
	// keeping the composer prompt only for the pre-team state avoids duplicating
	// the same durable run in two places.
}

func (a *App) teamTranscriptCard(c *ui.Context, message contracts.Message) {
	if message.ID == "" {
		return
	}
	for _, run := range a.state.TeamRuns {
		if run.SessionID == message.SessionID && run.MessageID == message.ID {
			a.teamRunCard(c, run)
		}
	}
}

func (a *App) teamRunCard(c *ui.Context, run contracts.TeamRun) {
	ui.Column(c.Key("team-card:"+run.ID)).FillWidth().Margin(0, 0, 8, 0).
		Padding(10, 12).Gap(8).Radius(10).Border(1, a.palette.Border).
		Background(a.palette.Overlay.Alpha(.34)).Children(func() {
		ui.Row(c.Key("team-card-heading:" + run.ID)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(24, 24).Radius(8).Background(a.palette.Accent.Alpha(.12)).Center().Children(func() { icon(c, "bot", 15) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, run.Name).SingleLine().FontWeight(600)
				ui.Text(c, tr(c, teamStatusLabel(run.Status))).FontSize(design.TextSize(c, design.TextSmall)).TextColor(teamStatusColor(a.palette, run.Status)).SingleLine()
			})
			ui.Text(c, fmt.Sprintf(tr(c, "%d members"), len(run.Members))).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
		})
		if run.Goal != "" {
			ui.Text(c, run.Goal).FillWidth().Wrap().TextColor(a.palette.Muted).MaxHeight(42)
		}
		if run.Summary != "" {
			ui.Text(c.Key("team-card-summary:"+run.ID), run.Summary).FillWidth().Wrap()
		}
		if run.Reason != "" {
			ui.Row(c.Key("team-card-reason:"+run.ID)).FillWidth().Gap(6).Padding(6, 8).Radius(7).Background(a.palette.Warning.Alpha(.10)).Children(func() {
				ui.Text(c, teamReasonLabel(c, run.Reason)).Grow(1).MinWidth(0).Wrap().TextColor(a.palette.Readable(a.palette.Warning))
				if teamNeedsReview(run.Reason) {
					textButton(c.Key("team-card-review:"+run.ID), tr(c, "Review team result")).OnClick(func() { a.openTeamWorkspace(run) })
				}
			})
		}
		ui.Row(c.Key("team-card-members:" + run.ID)).FillWidth().Gap(6).Wrap().Children(func() {
			for _, member := range run.Members {
				status := teamMemberStatus(member)
				ui.Row(c.Key("team-card-member:"+member.ID)).Padding(4, 7).Radius(6).Background(a.palette.Text.Alpha(.05)).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(teamStatusColor(a.palette, status)).Shrink(0)
					ui.Text(c, member.Name).SingleLine().MaxWidth(150)
				})
			}
		})
		ui.Row(c.Key("team-card-actions:" + run.ID)).FillWidth().Gap(6).Wrap().Children(func() {
			textButton(c.Key("team-card-details:"+run.ID), tr(c, "Open team")).OnClick(func() { a.openTeamWorkspace(run) })
			switch teamStatusLabel(run.Status) {
			case "Running":
				secondaryButton(c.Key("team-card-pause:"+run.ID), tr(c, "Pause team")).OnClick(func() { a.teamAction(run, "pause") })
			case "Paused":
				primaryButton(c.Key("team-card-resume:"+run.ID), tr(c, "Continue team")).OnClick(func() { a.teamAction(run, "resume") })
			}
			if teamStatusLabel(run.Status) == "Running" || teamStatusLabel(run.Status) == "Paused" {
				dangerButton(c.Key("team-card-end:"+run.ID), tr(c, "End team")).OnClick(func() { a.teamAction(run, "end") })
			}
		})
	})
}

func (a *App) teamAction(run contracts.TeamRun, action string) {
	if run.ID == "" {
		return
	}
	a.dispatch(contracts.Command{Kind: "team." + action, SessionID: run.SessionID, ProjectID: run.ProjectID,
		Team: &contracts.TeamCommand{TeamID: run.ID, SessionID: run.SessionID, ProjectID: run.ProjectID, Action: action}})
}

func (a *App) openTeamWorkspace(run contracts.TeamRun) {
	if a.workspace == nil {
		return
	}
	a.workspace.OpenTeam(run.ID, run.Name)
	if !a.rightExpanded {
		a.toggleWorkspaceExpanded()
	}
}

func (a *App) teamSetupDialog(c *ui.Context) {
	state := &a.teamUI
	if !state.open {
		return
	}
	a.settingsEditorDialog(c, "team-setup-dialog", "Build team", &state.open, state.saving, 720, state.errorText, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			controlTextInput(c.Key("team-name"), &state.name).Label(tr(c, "Team name")).Placeholder(tr(c, "Team name"))
			controlTextArea(c.Key("team-goal"), &state.goal).Label(tr(c, "Team goal")).Placeholder(tr(c, "Describe what the team should accomplish")).Height(96)
			controlTextArea(c.Key("team-instructions"), &state.instructions).Label(tr(c, "Instructions")).Placeholder(tr(c, "Describe how the team should work")).Height(100)
			if templates := a.teamTemplatesForProject(); len(templates) > 0 {
				var options []settingOption
				options = append(options, settingOption{value: "", label: "Custom team"})
				for _, template := range templates {
					options = append(options, settingOption{value: template.ID, label: template.Name})
				}
				teamTemplateSelect(c, &state.templateID, options, func() { a.applyTeamTemplate(state.templateID) })
			}
			a.resourceSelect(c, "team-scope", "Template scope", &state.scope, []settingOption{{value: "project", label: "This project"}, {value: "global", label: "All projects"}})
			ui.Row(c.Key("team-member-heading")).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr(c, "Temporary members")).FontWeight(600).Grow(1)
				ui.Text(c, tr(c, "These members are used only by this team")).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
			})
			for i := range state.members {
				a.teamMemberDefinitionRow(c, i, &state.members[i])
			}
			ui.Column(c.Key("team-member-add")).FillWidth().Padding(8).Gap(8).Radius(8).Border(1, a.palette.Border).Children(func() {
				ui.Text(c, tr(c, "Add a temporary member")).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
				ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
					controlTextInput(c.Key("team-new-member-name"), &state.newMember.Name).Label(tr(c, "Name")).Placeholder(tr(c, "Member name")).Grow(1)
					controlTextInput(c.Key("team-new-member-role"), &state.newMember.Role).Label(tr(c, "Role")).Placeholder(tr(c, "Role")).Grow(1)
				})
				a.teamMemberProfilePicker(c, "team-new-member-profile", &state.newMember.ProfileID)
				textButton(c.Key("team-add-member"), tr(c, "Add member")).Disabled(strings.TrimSpace(state.newMember.Name) == "").OnClick(func() {
					member := state.newMember
					member.Name, member.Role = strings.TrimSpace(member.Name), strings.TrimSpace(member.Role)
					state.members = append(state.members, member)
					state.newMember = contracts.TeamMemberDefinition{}
				})
			})
			controlCheckbox(c.Key("team-save-template"), &state.saveTemplate, tr(c, "Save this team as a template"))
		})
	}, func() {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("team-setup-cancel"), tr(c, "Cancel")).OnClick(func() { state.open = false })
			primaryButton(c.Key("team-setup-create"), tr(c, "Start team")).Disabled(strings.TrimSpace(state.name) == "" || strings.TrimSpace(state.goal) == "" || len(state.members) == 0).OnClick(a.createTeam)
		})
	})
}

func teamTemplateSelect(c *ui.Context, value *string, options []settingOption, changed func()) {
	sel := controlSelect(c.Key("team-template-select"), value)
	display := *value
	for _, option := range options {
		if option.value == display {
			display = option.label
			break
		}
	}
	sel.Trigger.FillWidth().Label(tr(c, "Team template")).OnChange(changed).Children(func() {
		ui.Text(c, tr(c, display)).Grow(1).MinWidth(0).SingleLine()
		icon(c, "alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		controlSelectPopup(c, panel).Children(func() {
			for _, option := range options {
				controlSelectItem(c, sel.Item(option.value)).Label(tr(c, "Team template") + " " + option.value).Children(func() { ui.Text(c, tr(c, option.label)) })
			}
		})
	})
}

func (a *App) teamMemberDefinitionRow(c *ui.Context, index int, member *contracts.TeamMemberDefinition) {
	state := &a.teamUI
	ui.Column(c.Key(fmt.Sprintf("team-member-definition:%d", index))).FillWidth().Padding(8).Gap(8).Radius(8).Border(1, a.palette.Border).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf(tr(c, "Member %d"), index+1)).FontWeight(600).Grow(1)
			inlineIconButton(c.Key(fmt.Sprintf("team-member-remove:%d", index)), "close", tr(c, "Remove member")).OnClick(func() {
				state.members = append(state.members[:index], state.members[index+1:]...)
			})
		})
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			controlTextInput(c.Key(fmt.Sprintf("team-member-name:%d", index)), &member.Name).Label(tr(c, "Name")).Grow(1)
			controlTextInput(c.Key(fmt.Sprintf("team-member-role:%d", index)), &member.Role).Label(tr(c, "Role")).Grow(1)
		})
		a.teamMemberProfilePicker(c, fmt.Sprintf("team-member-profile:%d", index), &member.ProfileID)
	})
}

func (a *App) createTeam() {
	state := &a.teamUI
	if a.sessionID == "" || len(state.members) == 0 {
		return
	}
	name, goal := strings.TrimSpace(state.name), strings.TrimSpace(state.goal)
	if name == "" || goal == "" {
		state.errorText = a.t("Enter a team name and goal.")
		return
	}
	templateID := state.templateID
	templateProjectID := ""
	if state.scope == "project" {
		templateProjectID = a.projectID
	}
	instructions := strings.TrimSpace(state.instructions)
	if instructions == "" {
		instructions = goal
	}
	template := contracts.TeamTemplate{ID: templateID, Name: name, Description: goal, Instructions: instructions, Scope: state.scope, ProjectID: templateProjectID, Members: slices.Clone(state.members)}
	initialTask := contracts.TeamTask{ID: "team-task-" + rand.Text(), Title: goal, Status: "pending"}
	teamCommand := contracts.TeamCommand{
		SessionID: a.sessionID, ProjectID: a.projectID, Name: name, Goal: goal, Scope: state.scope, TemplateID: templateID,
		MessageID: a.latestUserMessageID(a.sessionID), Template: &template, TaskID: initialTask.ID, Task: &initialTask, Action: "create",
	}
	if state.saveTemplate {
		template.ID = "team-template-" + strings.ToLower(rand.Text())
		teamCommand.TemplateID = template.ID
		teamCommand.Template = &template
		state.pendingTemplate = &template
	}
	state.pendingCreate = &teamCommand
	state.saving, state.errorText = true, ""
	if state.pendingTemplate != nil {
		a.dispatch(contracts.Command{Kind: "team.template.save", SessionID: a.sessionID, ProjectID: templateProjectID, Team: &contracts.TeamCommand{
			SessionID: a.sessionID, ProjectID: templateProjectID, Scope: state.scope, Template: state.pendingTemplate, Action: "save",
		}})
		return
	}
	a.dispatch(contracts.Command{Kind: "team.create", SessionID: a.sessionID, ProjectID: a.projectID, Team: state.pendingCreate})
}

// teamCommandFinished serializes the optional template save before the team
// create. This keeps a failed template write visible in the form instead of
// starting a run that claims to have been saved as a template.
func (a *App) teamCommandFinished(command contracts.Command, err error) {
	a.teamTemplateSettingsCommandFinished(command, err)
	state := &a.teamUI
	if command.Kind == "team.template.save" && state.pendingTemplate != nil {
		if err != nil {
			state.errorText, state.saving = err.Error(), false
			state.pendingTemplate, state.pendingCreate = nil, nil
			return
		}
		state.pendingTemplate = nil
		if state.pendingCreate != nil {
			create := *state.pendingCreate
			a.dispatch(contracts.Command{Kind: "team.create", SessionID: create.SessionID, ProjectID: create.ProjectID, Team: &create})
		}
		return
	}
	if command.Kind == "team.create" && state.pendingCreate != nil {
		if err != nil {
			state.errorText, state.saving = err.Error(), false
			state.pendingCreate = nil
			return
		}
		state.open, state.saving = false, false
		state.pendingCreate = nil
	}
}

func (a *App) latestUserMessageID(sessionID string) string {
	messages := a.state.Messages[sessionID]
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" && messages[i].ID != "" {
			return messages[i].ID
		}
	}
	return ""
}

func (a *App) sidebarTeamStatus(c *ui.Context, run contracts.TeamRun) {
	status := teamStatusLabel(run.Status)
	color := teamStatusColor(a.palette, run.Status)
	ui.Box(c).Size(12, 12).TextColor(color).Label(tr(c, "Team status") + ": " + tr(c, status)).Tooltip(tr(c, status)).Children(func() {
		if status == "Running" {
			ui.Spinner(c).Size(12, 12).TextColor(color)
			return
		}
		glyph := "clock-circle"
		if status == "Finished" {
			glyph = "check"
		} else if status == "Ended" {
			glyph = "stop"
		}
		icon(c, glyph, 12)
	})
}

func (a *App) teamWorkspaceView(c *ui.Context, teamID string) {
	run, ok := a.teamRun(teamID)
	if !ok {
		ui.Text(c, tr(c, "Team is no longer available")).Padding(16).Wrap()
		return
	}
	ui.Scroll(c.Key("team-workspace:" + teamID)).Fill().Padding(16).Gap(12).Children(func() {
		ui.Row(c.Key("team-workspace-header:" + teamID)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(28, 28).Radius(9).Background(a.palette.Accent.Alpha(.12)).Center().Children(func() { icon(c, "bot", 17) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, run.Name).FontSize(design.TextSize(c, design.TextXL)).FontWeight(600).Wrap()
				ui.Text(c, tr(c, teamStatusLabel(run.Status))).TextColor(teamStatusColor(a.palette, run.Status)).SingleLine()
			})
			if teamStatusLabel(run.Status) == "Running" {
				secondaryButton(c.Key("team-workspace-pause"), tr(c, "Pause team")).OnClick(func() { a.teamAction(run, "pause") })
			} else if teamStatusLabel(run.Status) == "Paused" {
				primaryButton(c.Key("team-workspace-resume"), tr(c, "Continue team")).OnClick(func() { a.teamAction(run, "resume") })
			}
			if teamStatusLabel(run.Status) == "Running" || teamStatusLabel(run.Status) == "Paused" {
				dangerButton(c.Key("team-workspace-end"), tr(c, "End team")).OnClick(func() { a.teamAction(run, "end") })
			}
		})
		if run.Goal != "" {
			ui.Text(c, run.Goal).FillWidth().Wrap().TextColor(a.palette.Muted)
		}
		if run.Reason != "" {
			ui.Row(c.Key("team-workspace-reason:"+run.ID)).FillWidth().Gap(8).Padding(8, 10).Radius(8).Background(a.palette.Warning.Alpha(.10)).Children(func() {
				ui.Text(c, teamReasonLabel(c, run.Reason)).Grow(1).MinWidth(0).Wrap().TextColor(a.palette.Readable(a.palette.Warning))
				if teamNeedsReview(run.Reason) {
					textButton(c.Key("team-workspace-review:"+run.ID), tr(c, "Review team result")).OnClick(func() { a.openTeamResolve(run, contracts.TeamMember{}, "completed") })
				}
			})
		}
		a.teamWorkspaceUsage(c, run)
		a.teamWorkspaceMembers(c, run)
		a.teamWorkspaceTasks(c, run)
		a.teamWorkspaceMessages(c, run)
		a.teamWorkspaceCommand(c, run)
	})
}

func (a *App) teamWorkspaceUsage(c *ui.Context, run contracts.TeamRun) {
	a.teamWorkspaceSection(c, "team-usage-section:"+run.ID, "Team usage", func() {
		ui.Row(c).FillWidth().Gap(12).Wrap().Children(func() {
			a.teamUsageMetric(c, "Total", run.Usage)
			a.teamUsageMetric(c, "Team lead", run.LeadUsage)
		})
	})
}

func (a *App) teamUsageMetric(c *ui.Context, label string, totals contracts.ModelRequestTotals) {
	ui.Column(c).MinWidth(120).Gap(2).Children(func() {
		ui.Text(c, tr(c, label)).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
		ui.Text(c, fmt.Sprintf(tr(c, "%d requests, %s tokens"), totals.Requests, a.metricNumber(totals.Input+totals.Output))).SingleLine().FontFeatures("tnum")
		ui.Text(c, fmt.Sprintf(tr(c, "%s input, %s output, %s cached"), a.metricNumber(totals.Input), a.metricNumber(totals.Output), a.metricNumber(totals.Cached))).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine().FontFeatures("tnum")
	})
}

func (a *App) teamWorkspaceSection(c *ui.Context, key, title string, body func()) {
	ui.Column(c.Key(key)).FillWidth().Gap(8).Padding(10, 12).Radius(10).Border(1, a.palette.Border).Children(func() {
		ui.Text(c, tr(c, title)).FontWeight(600)
		body()
	})
}

func (a *App) teamWorkspaceMembers(c *ui.Context, run contracts.TeamRun) {
	a.teamWorkspaceSection(c, "team-members-section:"+run.ID, "Members", func() {
		if len(run.Members) == 0 {
			ui.Text(c, tr(c, "No members yet")).TextColor(a.palette.Muted)
			return
		}
		for _, member := range run.Members {
			member := member
			status := teamMemberStatus(member)
			row := controlRowButton(c.Key("team-member-row:" + member.ID)).FillWidth().Label(member.Name).Gap(8)
			if member.SessionID != "" {
				row.OnClick(func() { a.workspace.OpenSession(member.SessionID) })
			}
			row.Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(teamStatusColor(a.palette, status)).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, member.Name).SingleLine()
					if member.Role != "" {
						ui.Text(c, member.Role).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
					}
					if member.Reason != "" {
						ui.Text(c, member.Reason).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Readable(a.palette.Warning)).Wrap()
					}
				})
				ui.Text(c, tr(c, status)).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
				if member.Usage.Requests > 0 {
					ui.Text(c, fmt.Sprintf(tr(c, "%d requests, %s tokens"), member.Usage.Requests, a.metricNumber(member.Usage.Input+member.Usage.Output))).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine().FontFeatures("tnum")
				}
				if member.SessionID != "" {
					icon(c, "alt-arrow-right", 13)
				}
				if teamMemberNeedsReview(member) {
					textButton(c.Key("team-member-complete:"+member.ID), tr(c, "Complete")).OnClick(func() { a.openTeamResolve(run, member, "completed") })
					textButton(c.Key("team-member-retry:"+member.ID), tr(c, "Retry")).OnClick(func() { a.resolveTeamMember(run, member, "retry") })
					textButton(c.Key("team-member-end:"+member.ID), tr(c, "End team member")).OnClick(func() { a.resolveTeamMember(run, member, "end") })
				}
			})
		}
	})
}

func (a *App) resolveTeamMember(run contracts.TeamRun, member contracts.TeamMember, action string) {
	sessionID := member.SessionID
	if sessionID == "" {
		sessionID = run.SessionID
	}
	a.dispatch(contracts.Command{Kind: "team.resolve", SessionID: sessionID, ProjectID: run.ProjectID, Team: &contracts.TeamCommand{
		TeamID: run.ID, SessionID: sessionID, MemberID: member.ID, Action: action,
	}})
}

func (a *App) openTeamResolve(run contracts.TeamRun, member contracts.TeamMember, action string) {
	a.teamUI.resolveOpen = true
	a.teamUI.resolveTeamID = run.ID
	a.teamUI.resolveMemberID = member.ID
	a.teamUI.resolveAction = action
	a.teamUI.resolveText = ""
}

func (a *App) teamResolveDialog(c *ui.Context) {
	state := &a.teamUI
	if !state.resolveOpen {
		return
	}
	run, ok := a.teamRun(state.resolveTeamID)
	if !ok {
		state.resolveOpen = false
		return
	}
	sessionID := run.SessionID
	for _, member := range run.Members {
		if member.ID == state.resolveMemberID && member.SessionID != "" {
			sessionID = member.SessionID
			break
		}
	}
	a.settingsEditorDialog(c, "team-resolve-dialog", "Review team result", &state.resolveOpen, false, 560, "", func() {
		ui.Text(c, tr(c, "Provide the verified result before completing this tool call.")).FillWidth().Wrap().TextColor(a.palette.Muted)
		controlTextArea(c.Key("team-resolve-result"), &state.resolveText).Label(tr(c, "Result")).Placeholder(tr(c, "What was verified?")).Height(120)
	}, func() {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("team-resolve-cancel"), tr(c, "Cancel")).OnClick(func() { state.resolveOpen = false })
			primaryButton(c.Key("team-resolve-submit"), tr(c, "Submit result")).Disabled(strings.TrimSpace(state.resolveText) == "").OnClick(func() {
				a.dispatch(contracts.Command{Kind: "team.resolve", SessionID: sessionID, ProjectID: run.ProjectID, Team: &contracts.TeamCommand{
					TeamID: run.ID, SessionID: sessionID, MemberID: state.resolveMemberID, Action: state.resolveAction, Text: strings.TrimSpace(state.resolveText),
				}})
				state.resolveOpen = false
			})
		})
	})
}

func (a *App) teamWorkspaceTasks(c *ui.Context, run contracts.TeamRun) {
	a.teamWorkspaceSection(c, "team-tasks-section:"+run.ID, "Tasks", func() {
		if len(run.Tasks) == 0 {
			ui.Text(c, tr(c, "No tasks yet")).TextColor(a.palette.Muted)
		} else {
			for _, task := range run.Tasks {
				task := task
				ui.Row(c.Key("team-task-row:"+task.ID)).FillWidth().Gap(8).AlignItems(ui.Start).Padding(6, 0).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Margin(5, 0, 0, 0).Background(teamStatusColor(a.palette, task.Status)).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, task.Title).Wrap()
						if task.Description != "" {
							ui.Text(c, task.Description).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Wrap()
						}
						ui.Text(c, tr(c, "Owner")+": "+a.teamTaskOwnerName(run, task.OwnerID)).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Wrap()
						if dependencies := a.teamTaskDependencyNames(run, task.DependsOn); dependencies != "" {
							ui.Text(c, tr(c, "Depends on")+": "+dependencies).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Wrap()
						}
						if task.Result != "" {
							ui.Text(c, tr(c, "Result")+": "+task.Result).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Wrap()
						}
					})
					ui.Text(c, tr(c, teamTaskStatus(task.Status))).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
					if teamCanMutate(run) && teamTaskStatus(task.Status) == "Blocked" {
						textButton(c.Key("team-task-retry:"+task.ID), tr(c, "Retry")).OnClick(func() { a.retryTeamTask(run, task) })
					}
				})
			}
		}
		if teamCanMutate(run) {
			ui.Column(c.Key("team-task-new:"+run.ID)).FillWidth().Gap(8).Padding(8, 0, 0, 0).Children(func() {
				controlTextInput(c.Key("team-task-title"), &a.teamUI.taskTitle).Label(tr(c, "New task")).Placeholder(tr(c, "Task title"))
				controlTextArea(c.Key("team-task-description"), &a.teamUI.taskDescription).Label(tr(c, "Description")).Placeholder(tr(c, "Optional details")).Height(64)
				if len(run.Members) > 0 {
					options := []settingOption{{value: "", label: "Assign later"}}
					for _, member := range run.Members {
						options = append(options, settingOption{value: member.ID, label: member.Name})
					}
					a.resourceSelect(c, "team-task-owner", "Owner", &a.teamUI.taskOwner, options)
				}
				textButton(c.Key("team-task-create"), tr(c, "Add task")).Disabled(strings.TrimSpace(a.teamUI.taskTitle) == "").OnClick(func() { a.createTeamTask(run) })
			})
		}
	})
}

func (a *App) teamTaskOwnerName(run contracts.TeamRun, ownerID string) string {
	if ownerID == "" {
		return a.t("Unassigned")
	}
	for _, member := range run.Members {
		if member.ID == ownerID {
			if member.Name != "" {
				return member.Name
			}
			break
		}
	}
	return ownerID
}

func (a *App) teamTaskDependencyNames(run contracts.TeamRun, dependencyIDs []string) string {
	if len(dependencyIDs) == 0 {
		return ""
	}
	names := make([]string, 0, len(dependencyIDs))
	for _, dependencyID := range dependencyIDs {
		name := dependencyID
		for _, task := range run.Tasks {
			if task.ID == dependencyID {
				if task.Title != "" {
					name = task.Title
				}
				break
			}
		}
		names = append(names, name)
	}
	return strings.Join(names, ", ")
}

func (a *App) createTeamTask(run contracts.TeamRun) {
	title := strings.TrimSpace(a.teamUI.taskTitle)
	if title == "" {
		return
	}
	task := contracts.TeamTask{ID: "team-task-" + rand.Text(), Title: title, Description: strings.TrimSpace(a.teamUI.taskDescription), OwnerID: a.teamUI.taskOwner, Status: "pending"}
	a.dispatch(contracts.Command{Kind: "team.task", SessionID: run.SessionID, ProjectID: run.ProjectID, Team: &contracts.TeamCommand{
		TeamID: run.ID, SessionID: run.SessionID, TaskID: task.ID, Action: "add", Task: &task,
	}})
	a.teamUI.taskTitle, a.teamUI.taskDescription = "", ""
}

func (a *App) retryTeamTask(run contracts.TeamRun, task contracts.TeamTask) {
	if !teamCanMutate(run) || task.ID == "" {
		return
	}
	clone := task
	clone.DependsOn = slices.Clone(task.DependsOn)
	a.dispatch(contracts.Command{Kind: "team.task", SessionID: run.SessionID, ProjectID: run.ProjectID, Team: &contracts.TeamCommand{
		TeamID: run.ID, SessionID: run.SessionID, TaskID: task.ID, Action: "retry", Task: &clone,
	}})
}

func (a *App) teamWorkspaceMessages(c *ui.Context, run contracts.TeamRun) {
	a.teamWorkspaceSection(c, "team-messages-section:"+run.ID, "Messages", func() {
		if len(run.Messages) == 0 {
			ui.Text(c, tr(c, "No team messages yet")).TextColor(a.palette.Muted)
			return
		}
		for _, message := range run.Messages {
			ui.Column(c.Key("team-message:"+message.ID)).FillWidth().Gap(2).Padding(6, 8).Radius(7).Background(a.palette.Text.Alpha(.04)).Children(func() {
				ui.Row(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, message.From).FontWeight(500).SingleLine()
					if message.To != "" {
						ui.Text(c, "→ "+message.To).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
					}
					if !message.At.IsZero() {
						ui.Text(c, i18n.MessageTime(a.state.Settings.General.Language, message.At, a.now())).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
					}
				})
				ui.Text(c, message.Text).FillWidth().Wrap()
			})
		}
	})
}

func (a *App) teamWorkspaceCommand(c *ui.Context, run contracts.TeamRun) {
	if !teamCanMutate(run) {
		return
	}
	a.teamWorkspaceSection(c, "team-command-section:"+run.ID, "Send a direct instruction", func() {
		if len(run.Members) > 0 {
			options := []settingOption{{value: "", label: "All members"}, {value: "lead", label: "Team lead"}}
			for _, member := range run.Members {
				options = append(options, settingOption{value: member.ID, label: member.Name})
			}
			a.resourceSelect(c, "team-direct-to", "Recipient", &a.teamUI.directTo, options)
		}
		controlTextArea(c.Key("team-direct-message"), &a.teamUI.messageDraft).Label(tr(c, "Instruction")).Placeholder(tr(c, "Tell the team or a member what to do next")).Height(80)
		primaryButton(c.Key("team-direct-send"), tr(c, "Send instruction")).Disabled(strings.TrimSpace(a.teamUI.messageDraft) == "").OnClick(func() { a.sendTeamMessage(run) })
	})
}

func (a *App) sendTeamMessage(run contracts.TeamRun) {
	text := strings.TrimSpace(a.teamUI.messageDraft)
	if text == "" {
		return
	}
	recipient := a.teamUI.directTo
	a.teamUI.messageDraft = ""
	a.dispatch(contracts.Command{Kind: "team.send", RequestID: "team-send-" + rand.Text(), SessionID: run.SessionID, ProjectID: run.ProjectID,
		Team: &contracts.TeamCommand{TeamID: run.ID, SessionID: run.SessionID, To: recipient, Text: text, Action: "send"}})
}
