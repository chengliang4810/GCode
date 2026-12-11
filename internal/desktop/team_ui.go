package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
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

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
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

func teamReasonLabel(reason string) string {
	if strings.EqualFold(strings.TrimSpace(reason), "host-restarted") {
		return tr("Host restarted; team is ready to continue")
	}
	return reason
}

func teamStatusColor(p design.Tokens, status string) style.Color {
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

func (a *App) teamTranscriptCard(message contracts.Message) {
	if message.ID == "" {
		return
	}
	for _, run := range a.state.TeamRuns {
		if run.SessionID == message.SessionID && run.MessageID == message.ID {
			a.teamRunCard(run)
		}
	}
}

func (a *App) teamRunCard(run contracts.TeamRun) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	viewport, _ := c.Size()
	open := func() { a.openTeamWorkspace(run, viewport) }
	// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("team-card:"+run.ID).Style(style.Width(style.Fill), style.MinWidth(0), style.Margin(0, 0, 8, 0), style.Padding(design.SpaceMD), style.Gap(design.SpaceMD), style.Radius(design.PanelRadius), style.BorderWidth(1), style.BorderColor(a.palette.Border), style.Background(style.Palette.
		Surface)).Children(func() {
		ui.Row().Key("team-card-heading:"+run.ID).Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Start)).Children(func() {
			controlResourceAvatar("bot")
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(run.Name).Style(style.MaxWidth(style.Percent(100)), style.FontWeight(600), style.FontSize(design.TextSize(design.TextLarge)))
					// TODO(mygo 1.0): .TextColor(a.palette.Readable(teamStatusColor(a.palette, run.Status))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr(teamStatusLabel(run.Status))).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Readable(teamStatusColor(a.palette, run.Status))))
				})
				if run.Goal != "" {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(run.Goal).Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
				}
			})
		})
		if run.Summary != "" {
			ui.Text(run.Summary).Key("team-card-summary:" + run.ID).Style(style.Width(style.Fill))
		}
		a.teamRunNotice("team-card", run, open)
		// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(a.palette.Border))
		ui.Row().Key("team-card-actions:"+run.ID).Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if completed, total := teamTaskProgress(run); total > 0 {
					label := fmt.Sprintf(tr("Tasks %d/%d"), completed, total)
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(label).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.FontFeatures("tnum"))
					ui.ProgressBar(float64(completed)/float64(total)).Key("team-task-progress:"+run.ID).
						Style(style.Grow(1), style.MinWidth(50), style.MaxWidth(160)).Label(label)
				}
			})
			// TODO(mygo 1.0): controlTeamChatLink no longer takes a context: give the key to the element it makes with .Key
			controlTeamChatLink(tr("Team chat")).OnClick(open)
			if teamStatusLabel(run.Status) == "Paused" {
				// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
				primaryButton(tr("Continue team")).OnClick(func() { a.teamAction(run, "resume") })
			}
		})
	})
}

func (a *App) teamRunNotice(key string, run contracts.TeamRun, review func()) {
	if run.Reason == "" {
		return
	}
	// TODO(mygo 1.0): .Background(a.palette.Warning.Alpha(.10)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key(key+"-reason:"+run.ID).Style(style.Width(style.Fill), style.Gap(6), style.Padding(8, 10), style.Radius(8), style.Background(a.palette.Warning.Alpha(.10))).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(teamReasonLabel(run.Reason)).Style(style.Width(style.Fill), style.TextColor(a.palette.Readable(a.palette.Warning)))
		if teamNeedsReview(run.Reason) {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Review team result")).OnClick(review)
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

func (a *App) sidebarTeamStatus(run contracts.TeamRun) {
	status := teamStatusLabel(run.Status)
	color := teamStatusColor(a.palette, run.Status)
	// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Width(12), style.Height(12), style.TextColor(color)).Label(tr("Team status") + ": " + tr(status)).Tooltip(tr(status)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if status == "Running" {
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Spinner().Style(style.Width(12), style.Height(12), style.TextColor(color))
			return
		}
		glyph := "clock-circle"
		if status == "Finished" {
			glyph = "check"
		} else if status == "Ended" {
			glyph = "stop"
		}
		icon(glyph, 12)
	})
}

func (a *App) teamWorkspaceView(teamID string) {
	c := ui.Current()
	run, ok := a.teamRun(teamID)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !ok {
		ui.Text(tr("Team is no longer available")).Style(style.Padding(16))
		return
	}
	draft := a.teamUI.draft(run)
	ui.Column().Key("team-workspace:"+teamID).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0)).Role(ui.RoleGroup).Label(tr("Team workspace")).Children(func() {
		ui.Column().Key("team-workspace-header:"+teamID).Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(12, 16, 0, 16), style.Gap(8)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
				controlResourceAvatar("bot")
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(run.Name).Style(style.Width(style.Fill), style.FontWeight(600), style.FontSize(design.TextSize(design.TextXL)))
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Textf(tr("%d members"), len(run.Members)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
				})
				if teamCanMutate(run) {
					// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
					iconButton("more-horizontal", tr("Team actions")).Menu(func(menu *ui.Menu) {
						// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
						if teamStatusLabel(run.Status) == "Running" {
							menu.Item(tr("Pause team")).OnClick(func() {
								a.teamAction(run, "pause")
							})
						} else if menu.Item(tr("Continue team")).Chosen() {
							a.teamAction(run, "resume")
						}
						menu.Item(tr("End team")).OnClick(func() {
							a.teamAction(run, "end")
						})
					})
				}
			})
			a.teamRunNotice("team-workspace", run, func() { a.openTeamResolve(run, contracts.TeamMember{}, "completed") })
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.UnderlineTabs(c.Key("team-workspace-tabs"), &draft.tab, []designsystem.Tab{
				{Key: "team-tab-chat", Label: tr("Team chat")},
				{Key: "team-tab-tasks", Label: tr("Tasks")},
				{Key: "team-tab-members", Label: tr("Members")},
			})
		})
		// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.NoShrink(true), style.Background(a.palette.Border))
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch draft.tab {
		case 1:
			ui.ScrollView().Key("team-tasks-view:"+teamID).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Padding(16)).Children(func() {
				a.teamWorkspaceTasks(run, draft)
			})
		case 2:
			ui.ScrollView().Key("team-members-view:"+teamID).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Padding(16), style.Gap(16)).Children(func() {
				a.teamWorkspaceMembers(run)
				a.teamWorkspaceUsage(run)
			})
		default:
			a.teamWorkspaceMessages(run, draft)
			a.teamWorkspaceCommand(run, draft)
		}
	})
}

func (a *App) teamWorkspaceUsage(run contracts.TeamRun) {
	a.teamWorkspaceSection("team-usage-section:"+run.ID, "Team usage", func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Wrap(true)).Children(func() {
			a.teamUsageMetric("Total", run.Usage)
			a.teamUsageMetric("Team lead", run.LeadUsage)
		})
	})
}

func (a *App) teamUsageMetric(label string, totals contracts.ModelRequestTotals) {
	ui.Column().Style(style.MinWidth(120), style.Gap(2)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.SingleLine(true))
		ui.Textf(tr("%d requests, %s tokens"), totals.Requests, a.metricNumber(totals.Input+totals.Output)).Style(style.SingleLine(true), style.FontFeatures("tnum"))
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Textf(tr("%s input, %s output, %s cached"), a.metricNumber(totals.Input), a.metricNumber(totals.Output), a.metricNumber(totals.Cached)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.SingleLine(true), style.FontFeatures("tnum"))
	})
}

func (a *App) teamWorkspaceSection(key, title string, body func()) {
	ui.Column().Key(key).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(a.palette.Border))
		ui.Text(tr(title)).Style(style.FontWeight(600))
		body()
	})
}

func (a *App) teamWorkspaceMembers(run contracts.TeamRun) {
	c := ui.Current()
	a.teamWorkspaceSection("team-members-section:"+run.ID, "Members", func() {
		if len(run.Members) == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("No members yet")).Style(style.TextColor(a.palette.Muted))
			return
		}
		for _, member := range run.Members {
			status := teamMemberStatusForRun(run, member)
			ui.Column().Key("team-member:"+member.ID).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(4)).Children(func() {
				content := func() {
					// TODO(mygo 1.0): .Background(teamStatusColor(a.palette, status)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(teamStatusColor(a.palette, status)), style.NoShrink(true))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(member.Name).Style(style.Width(style.Fill))
						ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
							// TODO(mygo 1.0): .TextColor(a.palette.Readable(teamStatusColor(a.palette, status))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(tr(status)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Readable(teamStatusColor(a.palette, status))), style.SingleLine(true))
							if member.Role != "" {
								// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(member.Role).Style(style.MaxWidth(style.Percent(100)), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
							}
						})
						if member.Usage.Requests > 0 {
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Textf(tr("%d requests, %s tokens"), member.Usage.Requests, a.metricNumber(member.Usage.Input+member.Usage.Output)).
								Style(style.Width(style.Fill), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.FontFeatures("tnum"))
						}
					})
					if member.SessionID != "" {
						icon("alt-arrow-right", 13)
					}
				}
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				rowContext := c.Key("team-member-row:" + member.ID)
				if member.SessionID != "" {
					designsystem.TeamMemberRow(rowContext).FillWidth().Label(member.Name).
						OnClick(func() { a.workspace.OpenSession(member.SessionID) }).Children(content)
				} else {
					// TODO(mygo 1.0): .Gap(design.Controls().TeamMemberGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row(rowContext).Style(style.Width(style.Fill), style.Gap(design.Controls().TeamMemberGap), style.Align(style.Center)).Children(content)
				}
				if member.Reason != "" {
					// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(member.Reason).Style(style.Width(style.Fill), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Readable(a.palette.Warning)))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if teamMemberNeedsReview(member) {
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Complete")).OnClick(func() { a.openTeamResolve(run, member, "completed") })
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Retry")).OnClick(func() { a.resolveTeamMember(run, member, "retry") })
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("End team member")).OnClick(func() { a.resolveTeamMember(run, member, "end") })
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

func (a *App) teamResolveDialog() {
	c := ui.Current()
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
	a.settingsEditorDialog("team-resolve-dialog", "Review team result", &state.resolveOpen, false, 560, "", func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Provide the verified result before completing this tool call.")).Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.TextArea(c.Key("team-resolve-result"), &state.resolveText).Label(tr("Result")).Placeholder(tr("What was verified?")).Height(120)
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).OnClick(func() { state.resolveOpen = false })
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Submit result")).Disabled(strings.TrimSpace(state.resolveText) == "").OnClick(func() {
				a.dispatch(contracts.Command{Kind: "team.resolve", SessionID: sessionID, ProjectID: run.ProjectID, Team: &contracts.TeamCommand{
					TeamID: run.ID, SessionID: sessionID, MemberID: state.resolveMemberID, Action: state.resolveAction, Text: strings.TrimSpace(state.resolveText),
				}})
				state.resolveOpen = false
			})
		})
	})
}

func (a *App) teamWorkspaceTasks(run contracts.TeamRun, draft *teamWorkspaceDraft) {
	c := ui.Current()
	a.teamWorkspaceSection("team-tasks-section:"+run.ID, "Tasks", func() {
		if len(run.Tasks) == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("No tasks yet")).Style(style.TextColor(a.palette.Muted))
		} else {
			for _, task := range run.Tasks {
				task := task
				ui.Row().Key("team-task-row:"+task.ID).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start), style.Padding(6, 0)).Children(func() {
					// TODO(mygo 1.0): .Background(teamStatusColor(a.palette, task.Status)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Margin(5, 0, 0, 0), style.Background(teamStatusColor(a.palette, task.Status)), style.NoShrink(true))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(task.Title).Style(style.Width(style.Fill), style.FontWeight(500))
						if task.Description != "" {
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(task.Description).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
						}
						ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
							// TODO(mygo 1.0): .TextColor(a.palette.Readable(teamStatusColor(a.palette, task.Status))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(tr(teamTaskStatus(task.Status))).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Readable(teamStatusColor(a.palette, task.Status))), style.SingleLine(true))
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(tr("Owner")+": "+a.teamTaskOwnerName(run, task.OwnerID)).Style(style.MaxWidth(style.Percent(100)), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
						})
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if dependencies := a.teamTaskDependencyNames(run, task.DependsOn); dependencies != "" {
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(tr("Depends on")+": "+dependencies).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
						}
						if task.Result != "" {
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(tr("Result")+": "+task.Result).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
						}
						a.modelDecisionDetails("team-task-decision:"+task.ID, task.ModelDecision)
						if teamCanMutate(run) && teamTaskStatus(task.Status) == "Blocked" {
							// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
							textButton(tr("Retry")).OnClick(func() { a.retryTeamTask(run, task) })
						}
					})
				})
			}
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if teamCanMutate(run) {
			ui.Column().Key("team-task-new:"+run.ID).Style(style.Width(style.Fill), style.Gap(8), style.Padding(8, 0, 0, 0)).Children(func() {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				designsystem.TextInput(c.Key("team-task-title"), &draft.taskTitle).Label(tr("New task")).Placeholder(tr("Task title"))
				designsystem.TextArea(c.Key("team-task-description"), &draft.taskDescription).Label(tr("Description")).Placeholder(tr("Optional details")).Height(64)
				if len(run.Members) > 0 {
					options := []settingOption{{value: "", label: "Assign later"}}
					for _, member := range run.Members {
						options = append(options, settingOption{value: member.ID, label: member.Name})
					}
					a.resourceSelect("team-task-owner", "Owner", &draft.taskOwner, options)
				}
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Add task")).Disabled(strings.TrimSpace(draft.taskTitle) == "").OnClick(func() { a.createTeamTask(run, draft) })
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
