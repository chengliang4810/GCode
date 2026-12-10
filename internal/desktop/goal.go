package desktop

import (
	"fmt"
	"gcode/internal/applog"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func goalStatusLabel(status contracts.GoalStatus) string {
	switch status {
	case contracts.GoalActive:
		return "In progress"
	case contracts.GoalVerifying:
		return "Verifying"
	case contracts.GoalPaused:
		return "Paused"
	case contracts.GoalResumePending:
		return "Waiting to resume"
	case contracts.GoalBudgetLimited:
		return "Budget reached"
	case contracts.GoalComplete:
		return "Complete"
	default:
		return string(status)
	}
}

func goalHeaderLabel(status contracts.GoalStatus) string {
	switch status {
	case contracts.GoalActive:
		return "Active goal"
	case contracts.GoalVerifying:
		return "Verifying goal"
	case contracts.GoalPaused:
		return "Paused goal"
	case contracts.GoalResumePending:
		return "Goal waiting to resume"
	case contracts.GoalBudgetLimited:
		return "Goal budget reached"
	case contracts.GoalComplete:
		return "Completed goal"
	default:
		return string(status)
	}
}

func goalElapsed(goal *contracts.SessionGoal, now time.Time) int64 {
	elapsed := max(int64(0), goal.TimeUsedMS)
	if (goal.Status == contracts.GoalActive || goal.Status == contracts.GoalVerifying) && goal.ActiveSince != nil {
		elapsed += max(int64(0), now.Sub(*goal.ActiveSince).Milliseconds())
	}
	return elapsed
}

func (a *App) goalUsageText(goal *contracts.SessionGoal) string {
	used := footerCount(uint64(max(int64(0), goal.TokensUsed)))
	if goal.UnknownUsageCount > 0 {
		if goal.TokenBudget != nil {
			return i18n.In(a.state.Settings.General.Language, "At least %s / %s Token. Usage incomplete.", used, footerCount(uint64(max(int64(0), *goal.TokenBudget))))
		}
		return i18n.In(a.state.Settings.General.Language, "At least %s Token. Usage incomplete.", used)
	}
	if goal.TokenBudget != nil {
		return i18n.In(a.state.Settings.General.Language, "%s / %s Token", used, footerCount(uint64(max(int64(0), *goal.TokenBudget))))
	}
	return i18n.In(a.state.Settings.General.Language, "%s Token used", used)
}

func (a *App) updateGoal(command contracts.Command) {
	if a.closed || a.goalActions[command.SessionID] {
		return
	}
	if a.goalActions == nil {
		a.goalActions = make(map[string]bool)
	}
	a.goalActions[command.SessionID] = true
	scope, generation := a.captureSessionScope()
	a.backgroundTask(func() func() {
		started := time.Now()
		applog.Printf(applog.Desktop, command.SessionID, "goal action started kind=%s session=%s goal=%s request=%s", command.Kind, command.SessionID, command.ID, command.RequestID)
		err := a.service.Execute(a.ctx, command)
		applog.Printf(applog.Desktop, command.SessionID, "goal action execute finished kind=%s session=%s goal=%s request=%s duration_ms=%d error=%v", command.Kind, command.SessionID, command.ID, command.RequestID, time.Since(started).Milliseconds(), err)
		snapshotStarted := time.Now()
		snapshot, snapshotErr := a.service.Snapshot(a.ctx, scope...)
		applog.Printf(applog.Desktop, command.SessionID, "goal action snapshot finished kind=%s session=%s goal=%s request=%s duration_ms=%d error=%v", command.Kind, command.SessionID, command.ID, command.RequestID, time.Since(snapshotStarted).Milliseconds(), snapshotErr)
		return func() {
			delete(a.goalActions, command.SessionID)
			if snapshotErr == nil && a.sessionGenerationCurrent(generation, scope) {
				a.apply(snapshot)
			} else if snapshotErr != nil && err == nil {
				err = snapshotErr
			}
			if err != nil {
				if a.sessionID == command.SessionID {
					a.errorText = err.Error()
				}
				if side := a.sideComposers[command.SessionID]; side != nil {
					side.Failure = err.Error()
				}
			}
		}
	})
}

func (a *App) goalBanner(c *ui.Context, session contracts.Session) {
	goal := session.Goal
	if goal == nil || session.SubagentType != "" {
		return
	}
	s := design.AttachedPanels()
	a.attachedComposerPanel(c, "composer-goal:"+session.ID, tr(c, "Goal"), s.Inset, false, func(c *ui.Context) {
		row := ui.Row(c).FillWidth().MinHeight(s.Height-s.Overlap-2).Padding(0, s.HeaderPadding).Gap(s.Gap).AlignItems(ui.Center)
		if goal.Status == contracts.GoalPaused && goal.Reason != "" {
			row.Tooltip(goal.Reason)
		} else if goal.Status == contracts.GoalResumePending {
			row.Tooltip(tr(c, "Resume after current tasks finish"))
		}
		row.Children(func() {
			icon(c, "goal", 13)
			ui.Text(c, tr(c, goalHeaderLabel(goal.Status))).Shrink(0).SingleLine().FontSize(design.TextSize(c, design.TextSmall)).FontWeight(500).
				Tooltip(fmt.Sprintf(tr(c, "Round %d"), goal.Iteration))
			objective := ui.Text(c.Key("goal-objective:"+session.ID), goal.Objective).Grow(1).MinWidth(0).SingleLine().FontSize(design.TextSize(c, design.TextSmall))
			ui.TooltipWhenTruncated(objective, objective, goal.Objective)
			ui.Text(c.Key("goal-duration:"+session.ID), i18n.Duration(a.state.Settings.General.Language, goalElapsed(goal, a.now()))).Shrink(0).SingleLine().FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).FontFeatures("tnum")
			pending := a.goalActions[session.ID]
			inlineIconButton(c.Key("goal-clear:"+session.ID), "trash-bin-minimalistic", tr(c, "Clear goal")).Disabled(pending).OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.clear", SessionID: session.ID, ID: goal.ID}) })
			switch goal.Status {
			case contracts.GoalActive, contracts.GoalVerifying:
				inlineIconButton(c.Key("goal-toggle:"+session.ID), "action-pause", tr(c, "Pause goal")).Disabled(pending).OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.pause", SessionID: session.ID, ID: goal.ID}) })
			case contracts.GoalPaused:
				button := inlineIconButton(c.Key("goal-toggle:"+session.ID), "action-play", tr(c, "Resume goal")).Disabled(pending)
				if session.Status == contracts.Working || session.Status == contracts.AwaitingInput || session.RunningSubagents > 0 {
					button.Tooltip(tr(c, "Resume after current tasks finish"))
				}
				button.OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.resume", SessionID: session.ID, ID: goal.ID}) })
			case contracts.GoalResumePending:
				inlineIconButton(c.Key("goal-toggle:"+session.ID), "close", tr(c, "Cancel pending resume")).Disabled(pending).OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.pause", SessionID: session.ID, ID: goal.ID}) })
			}
			inlineIconButton(c.Key("goal-edit:"+session.ID), "expand-arrows", tr(c, "Edit goal")).OnClick(func() { a.openGoalEditor(session.ID) })
		})
		if goal.Status == contracts.GoalActive || goal.Status == contracts.GoalVerifying {
			c.After(time.Second)
		}
	})
}
