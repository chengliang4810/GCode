package desktop

import (
	"fmt"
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
	a.drawGoalBanner(sessionID, func() contracts.Session {
		a.transcriptUpdates().Get()
		return a.sideSessionSnapshot(sessionID)
	})
}

func (a *App) goalBanner(session contracts.Session) {
	a.drawGoalBanner(session.ID, func() contracts.Session { return session })
}

func (a *App) drawGoalBanner(sessionID string, read func() contracts.Session) {
	ui.DynamicOn(func() string {
		session := read()
		if session.ManagedExecution() || session.Goal == nil {
			return ""
		}
		return session.Goal.ID
	}, func(goalID string) {
		if goalID == "" {
			return
		}
		initial := read().Goal
		goal := func() *contracts.SessionGoal {
			if current := read().Goal; current != nil && current.ID == goalID {
				return current
			}
			return initial
		}
		s := design.AttachedPanels()
		a.attachedComposerPanel("composer-goal:"+sessionID, tr("Goal"), s.Inset, false, func() {
			row := ui.Row().Style(style.Width(style.Fill), style.MinHeight(s.Height-s.Overlap-2), style.Padding(0, s.HeaderPadding), style.Gap(s.Gap), style.Align(style.Center)).
				Tooltip(func() string {
					current := goal()
					switch {
					case current.Phase == contracts.GoalWaiting:
						_, retry := i18n.GoalTiming(a.state.Settings.General.Language, current, a.now())
						return strings.TrimSpace(strings.Join([]string{current.Reason, retry}, "\n"))
					case current.Status == contracts.GoalPaused:
						return current.Reason
					case current.Phase == contracts.GoalQueued:
						return a.t("Resume after current tasks finish")
					default:
						return ""
					}
				})
			row.Children(func() {
				ui.DynamicOn(func() string {
					current := goal()
					switch {
					case current.Status == contracts.GoalPaused:
						return "action-pause"
					case current.Status == contracts.GoalComplete:
						return "check"
					case current.Phase == contracts.GoalQueued || current.Phase == contracts.GoalWaiting:
						return "clock-circle"
					default:
						return "goal"
					}
				}, func(glyph string) { icon(glyph, 13) })
				ui.Text(func() string { return a.t(goalHeaderLabel(goal())) }).
					Style(style.MinWidth(0), style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall)), style.FontWeight(500)).
					Tooltip(func() string { return fmt.Sprintf(a.t("Round %d"), goal().Iteration) })
				ui.Text(func() string { return goal().Objective }).Key("goal-objective:"+sessionID).
					Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall))).TooltipTruncated()
				ui.Dynamic(func() {
					current := goal()
					ui.Text(liveDuration(current.Running(), func() string {
						return i18n.Duration(a.state.Settings.General.Language, goalElapsed(current, a.now()))
					})).Key("goal-duration:"+sessionID).
						Style(style.NoShrink(true), style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.FontFeatures("tnum"))
				})
				pending := func() bool {
					a.transcriptUpdates().Get()
					return a.goalActions[sessionID]
				}
				action := func(kind string) { a.updateGoal(contracts.Command{Kind: kind, SessionID: sessionID, ID: goalID}) }
				inlineIconButton("trash-bin-minimalistic", tr("Clear goal")).Key("goal-clear:" + sessionID).Disabled(pending).OnClick(func() { action("goal.clear") })
				type goalControl struct{ glyph, label, command string }
				ui.DynamicOn(func() goalControl {
					current := goal()
					switch {
					case current.Status == contracts.GoalActive && current.Phase == contracts.GoalQueued:
						return goalControl{"close", "Cancel pending resume", "goal.pause"}
					case current.Status == contracts.GoalActive:
						return goalControl{"action-pause", "Pause goal", "goal.pause"}
					case current.Status == contracts.GoalPaused:
						return goalControl{"action-play", "Resume goal", "goal.resume"}
					default:
						return goalControl{}
					}
				}, func(control goalControl) {
					if control.command == "" {
						return
					}
					button := inlineIconButton(control.glyph, tr(control.label)).Key("goal-toggle:" + sessionID).Disabled(pending).
						OnClick(func() { action(control.command) })
					if control.command == "goal.resume" {
						button.Tooltip(func() string {
							session := read()
							if session.Status == contracts.Working || session.Status == contracts.AwaitingInput || session.RunningSubagents > 0 {
								return a.t("Resume after current tasks finish")
							}
							return a.t(control.label)
						})
					}
				})
				inlineIconButton("expand-arrows", tr("Edit goal")).Key("goal-edit:" + sessionID).OnClick(func() { a.openGoalEditor(sessionID) })
			})
		})
	})
}
