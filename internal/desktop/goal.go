package desktop

import (
	"fmt"
	"strings"
	"time"

	"gcode/internal/applog"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func goalStatusLabel(goal *contracts.SessionGoal) string {
	switch goal.Status {
	case contracts.GoalPaused:
		return "Paused"
	case contracts.GoalComplete:
		return "Complete"
	}
	switch goal.Phase {
	case contracts.GoalVerifying:
		return "Verifying"
	case contracts.GoalQueued:
		return "Waiting to resume"
	case contracts.GoalWaiting:
		return i18n.GoalWaitLabel(goal.Wait)
	default:
		return "In progress"
	}
}

func goalHeaderLabel(goal *contracts.SessionGoal) string {
	switch goal.Status {
	case contracts.GoalPaused:
		return "Paused goal"
	case contracts.GoalComplete:
		return "Completed goal"
	}
	switch goal.Phase {
	case contracts.GoalVerifying:
		return "Verifying goal"
	case contracts.GoalQueued:
		return "Goal waiting to resume"
	case contracts.GoalWaiting:
		return i18n.GoalWaitLabel(goal.Wait)
	default:
		return "Active goal"
	}
}

func goalElapsed(goal *contracts.SessionGoal, now time.Time) int64 {
	elapsed := max(int64(0), goal.TimeUsedMS)
	if goal.Running() && goal.ActiveSince != nil {
		elapsed += max(int64(0), now.Sub(*goal.ActiveSince).Milliseconds())
	}
	return elapsed
}

func (a *App) goalUsageText(goal *contracts.SessionGoal) string {
	used := footerCount(uint64(max(int64(0), goal.TokensUsed)))
	if goal.UnknownUsageCount > 0 {
		return i18n.In(a.state.Settings.General.Language, "At least %s Token. Usage incomplete.", used)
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
		glyph := "goal"
		if goal.Status == contracts.GoalPaused {
			glyph = "action-pause"
		} else if goal.Status == contracts.GoalComplete {
			glyph = "check"
		} else if goal.Phase == contracts.GoalQueued || goal.Phase == contracts.GoalWaiting {
			glyph = "clock-circle"
		}
		if goal.Phase == contracts.GoalWaiting {
			_, retry := i18n.GoalTiming(a.state.Settings.General.Language, goal, a.now())
			row.Tooltip(strings.TrimSpace(strings.Join([]string{goal.Reason, retry}, "\n")))
		} else if goal.Status == contracts.GoalPaused && goal.Reason != "" {
			row.Tooltip(goal.Reason)
		} else if goal.Phase == contracts.GoalQueued {
			row.Tooltip(tr(c, "Resume after current tasks finish"))
		}
		row.Children(func() {
			icon(c, glyph, 13)
			ui.Text(c, tr(c, goalHeaderLabel(goal))).MinWidth(0).SingleLine().FontSize(design.TextSize(c, design.TextSmall)).FontWeight(500).
				Tooltip(fmt.Sprintf(tr(c, "Round %d"), goal.Iteration))
			objective := ui.Text(c.Key("goal-objective:"+session.ID), goal.Objective).Grow(1).MinWidth(0).SingleLine().FontSize(design.TextSize(c, design.TextSmall))
			ui.TooltipWhenTruncated(objective, objective, goal.Objective)
			ui.Text(c.Key("goal-duration:"+session.ID), i18n.Duration(a.state.Settings.General.Language, goalElapsed(goal, a.now()))).Shrink(0).SingleLine().FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).FontFeatures("tnum")
			pending := a.goalActions[session.ID]
			inlineIconButton(c.Key("goal-clear:"+session.ID), "trash-bin-minimalistic", tr(c, "Clear goal")).Disabled(pending).OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.clear", SessionID: session.ID, ID: goal.ID}) })
			switch {
			case goal.Status == contracts.GoalActive && goal.Phase == contracts.GoalQueued:
				inlineIconButton(c.Key("goal-toggle:"+session.ID), "close", tr(c, "Cancel pending resume")).Disabled(pending).OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.pause", SessionID: session.ID, ID: goal.ID}) })
			case goal.Status == contracts.GoalActive:
				inlineIconButton(c.Key("goal-toggle:"+session.ID), "action-pause", tr(c, "Pause goal")).Disabled(pending).OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.pause", SessionID: session.ID, ID: goal.ID}) })
			case goal.Status == contracts.GoalPaused:
				button := inlineIconButton(c.Key("goal-toggle:"+session.ID), "action-play", tr(c, "Resume goal")).Disabled(pending)
				if session.Status == contracts.Working || session.Status == contracts.AwaitingInput || session.RunningSubagents > 0 {
					button.Tooltip(tr(c, "Resume after current tasks finish"))
				}
				button.OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.resume", SessionID: session.ID, ID: goal.ID}) })
			}
			inlineIconButton(c.Key("goal-edit:"+session.ID), "expand-arrows", tr(c, "Edit goal")).OnClick(func() { a.openGoalEditor(session.ID) })
		})
		if goal.Running() {
			c.After(time.Second)
		}
	})
}
