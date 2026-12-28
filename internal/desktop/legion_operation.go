package desktop

import (
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func legionStage(stage contracts.LegionStage) (string, string) {
	switch stage {
	case contracts.LegionScouting:
		return tr("Scouting"), "magnifer"
	case contracts.LegionPlanning:
		return tr("Planning"), "pen"
	case contracts.LegionAwaitingPlan:
		return tr("Awaiting plan approval"), "checklist"
	case contracts.LegionImplementing:
		return tr("Implementing"), "file-code"
	case contracts.LegionReviewing:
		return tr("Reviewing"), "eye"
	case contracts.LegionChangesRequested:
		return tr("Changes requested"), "refresh"
	case contracts.LegionFinalizing:
		return tr("Preparing results"), "document"
	case contracts.LegionAwaitingAcceptance:
		return tr("Awaiting acceptance"), "clock-circle"
	case contracts.LegionAccepted:
		return tr("Accepted"), "check"
	case contracts.LegionFailed:
		return tr("Failed"), "danger-triangle"
	case contracts.LegionStopping:
		return tr("Stopping…"), "action-pause"
	case contracts.LegionStopped:
		return tr("Stopped"), "stop"
	}
	return string(stage), "clock-circle"
}

func (a *App) legionStageIcon(stage contracts.LegionStage) {
	label, glyph := legionStage(stage)
	color := a.palette.Accent
	switch stage {
	case contracts.LegionStopped, contracts.LegionStopping:
		color = a.palette.Muted
	case contracts.LegionFailed:
		color = a.palette.Danger
	case contracts.LegionAccepted:
		color = a.palette.Success
	case contracts.LegionAwaitingAcceptance, contracts.LegionAwaitingPlan, contracts.LegionChangesRequested:
		color = a.palette.Warning
	}
	ui.Box().Role(ui.RoleStatus).Label(label).Tooltip(label).Style(s.NoShrink(true), s.TextColor(a.palette.Readable(color))).
		Children(func() { icon(glyph, design.Controls().IconSize) })
}

func legionMemberName(op *contracts.LegionOperation, id string) string {
	for _, member := range op.Members {
		if member.ID == id {
			return member.Name
		}
	}
	return id
}

func legionSection(title, text string) {
	if text != "" {
		automationSection(title, func() { ui.Text(text).Style(s.Width(s.Fill)).Selectable() })
	}
}

func (a *App) legionOperation(op contracts.LegionOperation) {
	ui.Column().Key("legion-operation-"+op.ID).Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		if !op.Active() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				automationSummaryTexts(op.SquadName, a.legionProject(op.ProjectID))
				controlResourceBadge(legionTemplateName(op.Template))
			})
		}
		ui.Text(op.Task).Style(s.Width(s.Fill), s.FontWeight(600)).Selectable()
		ui.Row().Key("legion-stage").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			a.legionStageIcon(op.Stage)
			label, _ := legionStage(op.Stage)
			ui.Text(label)
			controlResourceBadge(tr("Round %d", op.Round))
			at := op.UpdatedAt
			if !op.FinishedAt.IsZero() {
				at = op.FinishedAt
			}
			if !at.IsZero() {
				ui.Text(date(at.Local(), "Jan 2, 2006 15:04")).Style(s.TextColor(s.Palette.TextMuted))
			}
		})
		if op.Error != "" {
			inlineError(a.palette, "legion-error-"+op.ID, a.t(op.Error), 100)
		}
		if op.Active() && op.Stage != contracts.LegionStopping {
			a.legionOperationActions(&op)
		}
		legionSection("Operation result", op.Summary)
		if op.WinnerID != "" {
			ui.Text(tr("Selected implementation by %s", legionMemberName(&op, op.WinnerID))).Style(s.Width(s.Fill), s.FontWeight(600))
			for _, job := range slices.Backward(op.Jobs) {
				if job.MemberID == op.WinnerID && job.Stage == contracts.LegionImplementing && job.Status == contracts.LegionJobDone {
					legionWorktree(job)
					break
				}
			}
		}
		legionSection("Review findings", op.Review)
		legionSection("Rework feedback", op.Feedback)
		if op.Stage != contracts.LegionAwaitingPlan {
			a.legionJobs(&op)
		}
		legionSection("Plan", op.Plan)
		if len(op.Assignments) > 0 {
			automationSection("Assignments", func() {
				for _, task := range op.Assignments {
					ui.Column().Key("legion-assignment-"+task.MemberID).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.Text(legionMemberName(&op, task.MemberID)).Style(s.Width(s.Fill), s.FontWeight(600))
						ui.Text(task.Task).Style(s.Width(s.Fill)).Selectable()
						legionPaths(task.Paths)
					})
				}
			})
		}
		if op.Stage == contracts.LegionAwaitingPlan {
			a.legionJobs(&op)
		}
		legionSection("Standing orders", op.Orders)
		legionSection("Acceptance criteria", op.Objectives)
		a.legionRoster(op.Members)
	})
}

func (a *App) legionOperationActions(op *contracts.LegionOperation) {
	p := &a.legionUI
	command := func(action contracts.LegionAction) contracts.EditLegion {
		return contracts.EditLegion{Action: action, ProjectID: op.ProjectID, SquadID: op.SquadID, OperationID: op.ID}
	}
	ui.Row().Key("legion-actions").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Disabled(p.busy.Get).Children(func() {
		switch op.Stage {
		case contracts.LegionAwaitingPlan:
			primaryButton(tr("Approve plan")).Key("legion-confirm").OnClick(func() { a.legionAction(command(contracts.LegionConfirm)) })
		case contracts.LegionAwaitingAcceptance:
			primaryButton(tr("Accept")).Key("legion-accept").OnClick(func() { a.legionAction(command(contracts.LegionAccept)) })
		case contracts.LegionFailed:
			running := slices.ContainsFunc(op.Jobs, func(job contracts.LegionJob) bool {
				return job.Status == contracts.LegionJobStarting || job.Status == contracts.LegionJobRunning
			})
			primaryButton(tr("Retry")).Key("legion-retry").Disabled(running).
				OnClick(func() { a.legionAction(command(contracts.LegionRetry)) })
		}
		switch op.Stage {
		case contracts.LegionAwaitingPlan, contracts.LegionAwaitingAcceptance, contracts.LegionChangesRequested:
			secondaryButton(tr("Request rework")).Key("legion-rework").OnClick(func() { p.edit(command(contracts.LegionRework)) })
		}
		textButton(tr("Stop operation")).Key("legion-stop").OnClick(func() { p.edit(command(contracts.LegionStop)) })
	})
}

func (a *App) legionReworkForm() {
	d := &a.legionUI.draft
	for i := range a.state.Legion.Operations {
		op := &a.state.Legion.Operations[i]
		if op.ID != d.OperationID {
			continue
		}
		if op.Stage == contracts.LegionAwaitingPlan {
			ui.Text(tr("The commander will revise the plan.")).Style(s.Width(s.Fill))
		} else {
			options := []settingOption{{"", tr("All assigned engineers")}}
			for _, task := range op.Assignments {
				options = append(options, settingOption{task.MemberID, legionMemberName(op, task.MemberID)})
			}
			target := a.legionChoice("legion-rework-target", "Assign rework to", d.MemberID, options)
			ui.Watch(target.Get, func(id, _ string) { d.MemberID = id })
		}
		break
	}
	legionTextArea("legion-feedback", "Rework feedback", &d.Feedback, 128)
}

func (a *App) legionJobStatus(job contracts.LegionJob) string {
	switch job.Status {
	case contracts.LegionJobStarting:
		return "Starting…"
	case contracts.LegionJobRunning:
		i := a.state.SessionIndex(job.SessionID)
		if i >= 0 && a.state.Sessions[i].Status == contracts.AwaitingInput {
			return "Awaiting input"
		}
		return "Running"
	case contracts.LegionJobDone:
		return "Completed"
	case contracts.LegionJobFailed:
		return "Failed"
	case contracts.LegionJobStopping:
		return "Stopping…"
	case contracts.LegionJobStopped:
		return "Stopped"
	}
	return "Pending"
}

func (a *App) legionJobs(op *contracts.LegionOperation) {
	if len(op.Jobs) == 0 {
		return
	}
	automationSection("Task progress", func() {
		for _, job := range slices.Backward(op.Jobs) {
			a.legionJob(op, job)
		}
	})
}

func (a *App) legionJob(op *contracts.LegionOperation, job contracts.LegionJob) {
	var stage string
	switch job.Stage {
	case contracts.LegionScouting:
		stage = tr("Explore")
	case contracts.LegionPlanning:
		stage = tr("Plan")
	case contracts.LegionImplementing:
		stage = tr("Implementation")
	case contracts.LegionReviewing:
		stage = tr("Review")
	case contracts.LegionFinalizing:
		stage = tr("Operation result")
	}
	title := legionMemberName(op, job.MemberID) + "  " + stage + " (" + tr("Round %d", job.Round) + ")"
	selected := a.legionUI.expandedJob
	open := func() bool { return selected.Get() == job.ID }
	toggle := func() {
		if selected.Peek() == job.ID {
			selected.Set("")
		} else {
			selected.Set(job.ID)
		}
	}
	ui.Row().Key("legion-job-"+job.ID).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
		ui.DynamicOn(open, func(expanded bool) {
			glyph := "alt-arrow-right"
			if expanded {
				glyph = "alt-arrow-down"
			}
			disclosureIconButton(glyph, tr("Task details")+" "+title).Key("legion-expand-" + job.ID).OnClick(toggle)
		})
		ui.Column().Style(s.MinWidth(0), s.Grow(1)).Children(func() {
			duration := a.sessionActivityDuration(job.StartedAt, job.FinishedAt)
			draw := func(status string) {
				a.controlSessionActivity(title, status, duration).Key("legion-progress-" + job.ID).OnClick(toggle)
			}
			if job.Status != contracts.LegionJobRunning {
				draw(a.legionJobStatus(job))
				return
			}
			ui.DynamicOn(func() string {
				a.paneSessionUpdates().Get()
				return a.legionJobStatus(job)
			}, draw)
		})
		if job.SessionID != "" {
			iconButton("chat-round-line", tr("Open conversation")+" "+title).Key("legion-session-" + job.ID).
				Disabled(func() bool {
					a.paneSessionUpdates().Get()
					return !a.hasSession(job.SessionID)
				}).OnClick(func() { a.openTaskConversation(job.SessionID) })
		}
	})
	ui.Show(open, func() {
		ui.Column().Key("legion-job-detail-"+job.ID).Style(s.Width(s.Fill), s.Padding(4, 12, 12, 12), s.Gap(6)).Children(func() {
			ui.Text(job.Task).Style(s.Width(s.Fill)).Selectable()
			legionPaths(job.Paths)
			legionWorktree(job)
			legionSection("Rework feedback", job.Feedback)
			if job.Error != "" {
				inlineError(a.palette, "legion-job-error-"+job.ID, a.t(job.Error), 120)
			}
			legionSection("Task result", job.Output)
		})
	})
}

func legionPaths(paths []string) {
	if len(paths) > 0 {
		ui.Text(strings.Join(paths, "\n")).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted)).Selectable()
	}
}

func legionWorktree(job contracts.LegionJob) {
	if job.Branch != "" {
		ui.Text(job.Branch).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted)).Selectable()
	}
	if job.WorktreePath != "" {
		ui.Text(job.WorktreePath).Style(s.Width(s.Fill)).Selectable()
	}
}
