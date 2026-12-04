package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

// teamUIState contains only drafts and navigation state. Team runs and
// templates remain owned by the core snapshot, so a reconnect cannot leave a
// second, stale copy in the desktop client.
type teamUIState struct {
	drafts          map[string]*teamWorkspaceDraft
	resolveOpen     bool
	resolveTeamID   string
	resolveMemberID string
	resolveAction   string
	resolveText     string
}

type teamWorkspaceDraft struct {
	tab             int
	messageScroll   ui.ScrollState
	lastMessageID   string
	messageDraft    string
	directTo        string
	taskTitle       string
	taskDescription string
	taskOwner       string
}

func (s *teamUIState) draft(run contracts.TeamRun) *teamWorkspaceDraft {
	draft := s.drafts[run.ID]
	if draft == nil {
		if s.drafts == nil {
			s.drafts = make(map[string]*teamWorkspaceDraft)
		}
		draft = &teamWorkspaceDraft{}
		s.drafts[run.ID] = draft
	}
	hasMember := func(id string) bool {
		return slices.ContainsFunc(run.Members, func(member contracts.TeamMember) bool { return member.ID == id })
	}
	if draft.directTo != "" && draft.directTo != "lead" && !hasMember(draft.directTo) {
		draft.directTo = ""
	}
	if draft.taskOwner != "" && !hasMember(draft.taskOwner) {
		draft.taskOwner = ""
	}
	return draft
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

// teamMemberStatusForRun avoids showing a stale pending/working projection once
// the run itself has reached a terminal state. The core may leave an idle
// member status behind when it closes the run, but the run status still tells
// the user whether that work finished or was stopped.
func teamMemberStatusForRun(run contracts.TeamRun, member contracts.TeamMember) string {
	status := teamMemberStatus(member)
	if status != "Pending" && status != "Running" && status != "Awaiting input" {
		return status
	}
	switch teamStatusLabel(run.Status) {
	case "Finished":
		return "Completed"
	case "Ended":
		return "Stopped"
	default:
		return status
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

func teamTaskProgress(run contracts.TeamRun) (completed, total int) {
	total = len(run.Tasks)
	for _, task := range run.Tasks {
		if teamTaskStatus(task.Status) == "Completed" {
			completed++
		}
	}
	return completed, total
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
	viewport, _ := c.Size()
	open := func() { a.openTeamWorkspace(run, viewport) }
	ui.Column(c.Key("team-card:"+run.ID)).FillWidth().MinWidth(0).Margin(0, 0, 8, 0).
		Padding(design.SpaceMD).Gap(design.SpaceMD).Radius(design.PanelRadius).Border(1, a.palette.Border).
		Background(c.Theme().Surface).Children(func() {
		ui.Row(c.Key("team-card-heading:" + run.ID)).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
			controlResourceAvatar(c, "bot")
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, run.Name).MaxWidthPercent(100).Wrap().FontWeight(600).FontSize(design.TextSize(c, design.TextLarge))
					ui.Text(c, tr(c, teamStatusLabel(run.Status))).FontSize(design.TextSize(c, design.TextSmall)).
						TextColor(a.palette.Readable(teamStatusColor(a.palette, run.Status)))
				})
				if run.Goal != "" {
					ui.Text(c, run.Goal).FillWidth().Wrap().TextColor(a.palette.Muted)
				}
			})
		})
		if run.Summary != "" {
			ui.Text(c.Key("team-card-summary:"+run.ID), run.Summary).FillWidth().Wrap()
		}
		a.teamRunNotice(c, "team-card", run, open)
		ui.Box(c).FillWidth().Height(1).Background(a.palette.Border)
		ui.Row(c.Key("team-card-actions:" + run.ID)).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				if completed, total := teamTaskProgress(run); total > 0 {
					label := fmt.Sprintf(tr(c, "Tasks %d/%d"), completed, total)
					ui.Text(c, label).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).FontFeatures("tnum")
					ui.Progress(c.Key("team-task-progress:"+run.ID), float64(completed)/float64(total)).
						Grow(1).MinWidth(50).MaxWidth(160).Label(label)
				}
			})
			controlTeamChatLink(c.Key("team-card-details:"+run.ID), tr(c, "Team chat")).OnClick(open)
			if teamStatusLabel(run.Status) == "Paused" {
				primaryButton(c.Key("team-card-resume:"+run.ID), tr(c, "Continue team")).OnClick(func() { a.teamAction(run, "resume") })
			}
		})
	})
}

func (a *App) teamRunNotice(c *ui.Context, key string, run contracts.TeamRun, review func()) {
	if run.Reason == "" {
		return
	}
	ui.Column(c.Key(key+"-reason:"+run.ID)).FillWidth().Gap(6).Padding(8, 10).Radius(8).
		Background(a.palette.Warning.Alpha(.10)).Children(func() {
		ui.Text(c, teamReasonLabel(c, run.Reason)).FillWidth().Wrap().TextColor(a.palette.Readable(a.palette.Warning))
		if teamNeedsReview(run.Reason) {
			textButton(c.Key(key+"-review:"+run.ID), tr(c, "Review team result")).OnClick(review)
		}
	})
}

func (a *App) teamAction(run contracts.TeamRun, action string) {
	if run.ID == "" {
		return
	}
	a.dispatch(contracts.Command{Kind: "team." + action, SessionID: run.SessionID, ProjectID: run.ProjectID,
		Team: &contracts.TeamCommand{TeamID: run.ID, SessionID: run.SessionID, ProjectID: run.ProjectID, Action: action}})
}

func (a *App) openTeamWorkspace(run contracts.TeamRun, viewport float32) {
	if a.workspace == nil {
		return
	}
	a.teamUI.draft(run).tab = 0
	a.workspace.OpenTeam(run.ID, run.Name)
	minimum := design.ChatMin + design.RightMin
	if a.sidebar {
		minimum += a.sidebarWidth
	}
	if !a.rightExpanded && viewport < minimum {
		a.toggleWorkspaceExpanded()
	}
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
	draft := a.teamUI.draft(run)
	ui.Column(c.Key("team-workspace:" + teamID)).Fill().MinWidth(0).MinHeight(0).Role(ui.RoleGroup).Label(tr(c, "Team workspace")).Children(func() {
		ui.Column(c.Key("team-workspace-header:"+teamID)).FillWidth().Shrink(0).Padding(12, 16, 0, 16).Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				controlResourceAvatar(c, "bot")
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, run.Name).FillWidth().Wrap().FontWeight(600).FontSize(design.TextSize(c, design.TextXL))
					ui.Text(c, fmt.Sprintf(tr(c, "%d members"), len(run.Members))).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
				})
				if teamCanMutate(run) {
					iconButton(c.Key("team-workspace-actions:"+teamID), "more-horizontal", tr(c, "Team actions")).Menu(func(menu *ui.Menu) {
						if teamStatusLabel(run.Status) == "Running" {
							if menu.Item(tr(c, "Pause team")).Chosen() {
								a.teamAction(run, "pause")
							}
						} else if menu.Item(tr(c, "Continue team")).Chosen() {
							a.teamAction(run, "resume")
						}
						if menu.Item(tr(c, "End team")).Chosen() {
							a.teamAction(run, "end")
						}
					})
				}
			})
			a.teamRunNotice(c, "team-workspace", run, func() { a.openTeamResolve(run, contracts.TeamMember{}, "completed") })
			designsystem.UnderlineTabs(c.Key("team-workspace-tabs"), &draft.tab, []designsystem.Tab{
				{Key: "team-tab-chat", Label: tr(c, "Team chat")},
				{Key: "team-tab-tasks", Label: tr(c, "Tasks")},
				{Key: "team-tab-members", Label: tr(c, "Members")},
			})
		})
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(a.palette.Border)
		switch draft.tab {
		case 1:
			ui.Scroll(c.Key("team-tasks-view:" + teamID)).FillWidth().Grow(1).MinHeight(0).Padding(16).Children(func() {
				a.teamWorkspaceTasks(c, run, draft)
			})
		case 2:
			ui.Scroll(c.Key("team-members-view:" + teamID)).FillWidth().Grow(1).MinHeight(0).Padding(16).Gap(16).Children(func() {
				a.teamWorkspaceMembers(c, run)
				a.teamWorkspaceUsage(c, run)
			})
		default:
			a.teamWorkspaceMessages(c, run, draft)
			a.teamWorkspaceCommand(c, run, draft)
		}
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
	ui.Column(c.Key(key)).FillWidth().MinWidth(0).Gap(8).Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(a.palette.Border)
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
			status := teamMemberStatusForRun(run, member)
			ui.Column(c.Key("team-member:" + member.ID)).FillWidth().MinWidth(0).Gap(4).Children(func() {
				content := func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(teamStatusColor(a.palette, status)).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, member.Name).FillWidth().Wrap()
						ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
							ui.Text(c, tr(c, status)).FontSize(design.TextSize(c, design.TextSmall)).
								TextColor(a.palette.Readable(teamStatusColor(a.palette, status))).SingleLine()
							if member.Role != "" {
								ui.Text(c, member.Role).MaxWidthPercent(100).Wrap().FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
							}
						})
						if member.Usage.Requests > 0 {
							ui.Text(c, fmt.Sprintf(tr(c, "%d requests, %s tokens"), member.Usage.Requests, a.metricNumber(member.Usage.Input+member.Usage.Output))).
								FillWidth().Wrap().FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).FontFeatures("tnum")
						}
					})
					if member.SessionID != "" {
						icon(c, "alt-arrow-right", 13)
					}
				}
				rowContext := c.Key("team-member-row:" + member.ID)
				if member.SessionID != "" {
					designsystem.TeamMemberRow(rowContext).FillWidth().Label(member.Name).
						OnClick(func() { a.workspace.OpenSession(member.SessionID) }).Children(content)
				} else {
					ui.Row(rowContext).FillWidth().Gap(design.Controls().TeamMemberGap).AlignItems(ui.Center).Children(content)
				}
				if member.Reason != "" {
					ui.Text(c, member.Reason).FillWidth().Wrap().FontSize(design.TextSize(c, design.TextSmall)).
						TextColor(a.palette.Readable(a.palette.Warning))
				}
				if teamMemberNeedsReview(member) {
					ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
						textButton(c.Key("team-member-complete:"+member.ID), tr(c, "Complete")).OnClick(func() { a.openTeamResolve(run, member, "completed") })
						textButton(c.Key("team-member-retry:"+member.ID), tr(c, "Retry")).OnClick(func() { a.resolveTeamMember(run, member, "retry") })
						textButton(c.Key("team-member-end:"+member.ID), tr(c, "End team member")).OnClick(func() { a.resolveTeamMember(run, member, "end") })
					})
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
		designsystem.TextArea(c.Key("team-resolve-result"), &state.resolveText).Label(tr(c, "Result")).Placeholder(tr(c, "What was verified?")).Height(120)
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

func (a *App) teamWorkspaceTasks(c *ui.Context, run contracts.TeamRun, draft *teamWorkspaceDraft) {
	a.teamWorkspaceSection(c, "team-tasks-section:"+run.ID, "Tasks", func() {
		if len(run.Tasks) == 0 {
			ui.Text(c, tr(c, "No tasks yet")).TextColor(a.palette.Muted)
		} else {
			for _, task := range run.Tasks {
				task := task
				ui.Row(c.Key("team-task-row:"+task.ID)).FillWidth().Gap(8).AlignItems(ui.Start).Padding(6, 0).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Margin(5, 0, 0, 0).Background(teamStatusColor(a.palette, task.Status)).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, task.Title).FillWidth().Wrap().FontWeight(500)
						if task.Description != "" {
							ui.Text(c, task.Description).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Wrap()
						}
						ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
							ui.Text(c, tr(c, teamTaskStatus(task.Status))).FontSize(design.TextSize(c, design.TextSmall)).
								TextColor(a.palette.Readable(teamStatusColor(a.palette, task.Status))).SingleLine()
							ui.Text(c, tr(c, "Owner")+": "+a.teamTaskOwnerName(run, task.OwnerID)).MaxWidthPercent(100).
								FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Wrap()
						})
						if dependencies := a.teamTaskDependencyNames(run, task.DependsOn); dependencies != "" {
							ui.Text(c, tr(c, "Depends on")+": "+dependencies).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Wrap()
						}
						if task.Result != "" {
							ui.Text(c, tr(c, "Result")+": "+task.Result).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Wrap()
						}
						a.modelDecisionDetails(c, "team-task-decision:"+task.ID, task.ModelDecision)
						if teamCanMutate(run) && teamTaskStatus(task.Status) == "Blocked" {
							textButton(c.Key("team-task-retry:"+task.ID), tr(c, "Retry")).OnClick(func() { a.retryTeamTask(run, task) })
						}
					})
				})
			}
		}
		if teamCanMutate(run) {
			ui.Column(c.Key("team-task-new:"+run.ID)).FillWidth().Gap(8).Padding(8, 0, 0, 0).Children(func() {
				designsystem.TextInput(c.Key("team-task-title"), &draft.taskTitle).Label(tr(c, "New task")).Placeholder(tr(c, "Task title"))
				designsystem.TextArea(c.Key("team-task-description"), &draft.taskDescription).Label(tr(c, "Description")).Placeholder(tr(c, "Optional details")).Height(64)
				if len(run.Members) > 0 {
					options := []settingOption{{value: "", label: "Assign later"}}
					for _, member := range run.Members {
						options = append(options, settingOption{value: member.ID, label: member.Name})
					}
					a.resourceSelect(c, "team-task-owner", "Owner", &draft.taskOwner, options)
				}
				textButton(c.Key("team-task-create"), tr(c, "Add task")).Disabled(strings.TrimSpace(draft.taskTitle) == "").OnClick(func() { a.createTeamTask(run, draft) })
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

func (a *App) teamParticipantName(run contracts.TeamRun, participant string) string {
	participant = strings.TrimSpace(participant)
	if participant == "" {
		return ""
	}
	if participant == run.SessionID {
		return a.t("Team lead")
	}
	switch participant {
	case "lead":
		return a.t("Team lead")
	case "user":
		return a.t("User")
	case "*":
		return a.t("All members")
	}
	for _, member := range run.Members {
		if member.ID != participant && member.SessionID != participant {
			continue
		}
		if name := strings.TrimSpace(member.Name); name != "" {
			return name
		}
		return participant
	}
	return participant
}

func (a *App) createTeamTask(run contracts.TeamRun, draft *teamWorkspaceDraft) {
	title := strings.TrimSpace(draft.taskTitle)
	if title == "" {
		return
	}
	task := contracts.TeamTask{ID: "team-task-" + rand.Text(), Title: title, Description: strings.TrimSpace(draft.taskDescription), OwnerID: draft.taskOwner, Status: "pending"}
	a.dispatch(contracts.Command{Kind: "team.task", SessionID: run.SessionID, ProjectID: run.ProjectID, Team: &contracts.TeamCommand{
		TeamID: run.ID, SessionID: run.SessionID, TaskID: task.ID, Action: "add", Task: &task,
	}})
	draft.taskTitle, draft.taskDescription = "", ""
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

func (a *App) sendTeamMessage(run contracts.TeamRun, draft *teamWorkspaceDraft) {
	text := strings.TrimSpace(draft.messageDraft)
	if text == "" || !teamCanMutate(run) {
		return
	}
	recipient := draft.directTo
	draft.messageScroll.Y = draft.messageScroll.MaxY
	draft.messageDraft = ""
	a.dispatch(contracts.Command{Kind: "team.send", RequestID: "team-send-" + rand.Text(), SessionID: run.SessionID, ProjectID: run.ProjectID,
		Team: &contracts.TeamCommand{TeamID: run.ID, SessionID: run.SessionID, To: recipient, Text: text, Action: "send"}})
}
