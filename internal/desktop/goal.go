package desktop

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"gcode/internal/applog"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/style"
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
	a.publishTranscriptUpdates()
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
			defer a.publishTranscriptUpdates()
			if snapshotErr == nil && a.sessionGenerationCurrent(generation, scope) {
				a.apply(snapshot)
			} else if snapshotErr != nil && err == nil {
				err = snapshotErr
			}
			if err != nil {
				if a.sessionID == command.SessionID {
					a.setError(err.Error())
				}
				if side := a.sideComposers[command.SessionID]; side != nil {
					side.setFailure(err.Error())
				}
			}
		}
	})
}

func (a *App) liveGoalBanner(sessionID string) {
	type bannerState struct {
		goal          *contracts.SessionGoal
		status        contracts.SessionStatus
		busySubagents bool
	}
	state := ui.NewMemoFunc(func() bannerState {
		a.transcriptUpdates().Get()
		for _, session := range a.state.Sessions {
			if session.ID == sessionID && session.SubagentType == "" && session.Goal != nil {
				return bannerState{session.Goal, session.Status, session.RunningSubagents > 0}
			}
		}
		return bannerState{}
	}, func(before, after bannerState) bool { return reflect.DeepEqual(before, after) })
	ui.Dynamic(func() {
		current := state.Get()
		session := contracts.Session{ID: sessionID, Status: current.status, Goal: current.goal}
		if current.busySubagents {
			session.RunningSubagents = 1
		}
		a.goalBanner(session)
	})
}

func (a *App) goalBanner(session contracts.Session) {
	goal := session.Goal
	if goal == nil || session.SubagentType != "" {
		return
	}
	s := design.AttachedPanels()
	a.attachedComposerPanel("composer-goal:"+session.ID, tr("Goal"), s.Inset, false, func() {
		// TODO(mygo 1.0): .MinHeight(s.Height - s.Overlap - 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(s.HeaderPadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(s.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row := ui.Row().Style(style.Width(style.Fill), style.MinHeight(s.Height-s.Overlap-2), style.Padding(0, s.HeaderPadding), style.Gap(s.Gap), style.Align(style.Center))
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
			row.Tooltip(tr("Resume after current tasks finish"))
		}
		row.Children(func() {
			icon(glyph, 13)
			ui.Text(tr(goalHeaderLabel(goal))).Style(style.MinWidth(0), style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall)), style.FontWeight(500)).
				Tooltip(fmt.Sprintf(tr("Round %d"), goal.Iteration))
			objective := ui.Text(goal.Objective).Key("goal-objective:"+session.ID).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall)))
			objective.TooltipTruncated()
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(liveDuration(goal.Running(), func() string { return i18n.Duration(a.state.Settings.General.Language, goalElapsed(goal, a.now())) })).Key("goal-duration:"+session.ID).Style(style.NoShrink(true), style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.FontFeatures("tnum"))
			pending := func() bool {
				a.transcriptUpdates().Get()
				return a.goalActions[session.ID]
			}
			// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
			inlineIconButton("trash-bin-minimalistic", tr("Clear goal")).Disabled(pending).OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.clear", SessionID: session.ID, ID: goal.ID}) })
			switch {
			case goal.Status == contracts.GoalActive && goal.Phase == contracts.GoalQueued:
				// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
				inlineIconButton("close", tr("Cancel pending resume")).Disabled(pending).OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.pause", SessionID: session.ID, ID: goal.ID}) })
			case goal.Status == contracts.GoalActive:
				// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
				inlineIconButton("action-pause", tr("Pause goal")).Disabled(pending).OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.pause", SessionID: session.ID, ID: goal.ID}) })
			case goal.Status == contracts.GoalPaused:
				// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
				button := inlineIconButton("action-play", tr("Resume goal")).Disabled(pending)
				if session.Status == contracts.Working || session.Status == contracts.AwaitingInput || session.RunningSubagents > 0 {
					button.Tooltip(tr("Resume after current tasks finish"))
				}
				button.OnClick(func() { a.updateGoal(contracts.Command{Kind: "goal.resume", SessionID: session.ID, ID: goal.ID}) })
			}
			// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
			inlineIconButton("expand-arrows", tr("Edit goal")).OnClick(func() { a.openGoalEditor(session.ID) })
		})
	})
}
