package desktop

import (
	"fmt"
	"strings"
	"time"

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
	case contracts.GoalBlocked:
		return "Blocked"
	case contracts.GoalUsageLimited:
		return "Usage limit reached"
	case contracts.GoalBudgetLimited:
		return "Token budget reached"
	default:
		return "In progress"
	}
}

func goalHeaderLabel(goal *contracts.SessionGoal) string {
	switch goal.Status {
	case contracts.GoalActive:
		return "Active goal"
	case contracts.GoalPaused:
		return "Paused goal"
	case contracts.GoalComplete:
		return "Completed goal"
	case contracts.GoalBlocked:
		return "Blocked goal"
	default:
		return goalStatusLabel(goal)
	}
}

func goalGlyph(status contracts.GoalStatus) string {
	switch status {
	case contracts.GoalPaused:
		return "action-pause"
	case contracts.GoalComplete:
		return "check"
	case contracts.GoalBlocked:
		return "danger-triangle"
	case contracts.GoalUsageLimited:
		return "clock-circle"
	case contracts.GoalBudgetLimited:
		return "wallet"
	default:
		return "goal"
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
	if goal.TokenBudget != nil {
		used += " / " + footerCount(uint64(*goal.TokenBudget))
	}
	if goal.UnknownUsageCount > 0 {
		return i18n.In(a.state.Settings.General.Language, "At least %s Token. Usage incomplete.", used)
	}
	return i18n.In(a.state.Settings.General.Language, "%s Token used", used)
}

func (a *App) updateGoal(command contracts.UpdateGoal, editor *goalEditorState) {
	id := command.SessionID
	if a.closed || a.goalActions[id] {
		return
	}
	if a.goalActions == nil {
		a.goalActions = make(map[string]bool)
	}
	a.goalActions[id] = true
	a.publishTranscriptUpdates()
	scope, generation := a.captureSessionScope()
	a.backgroundTask(func() func() {
		err := a.service.UpdateGoal(a.ctx, command)
		snapshot, snapshotErr := a.service.Snapshot(a.ctx, scope...)
		return func() {
			delete(a.goalActions, id)
			defer a.publishTranscriptUpdates()
			current := a.sessionGenerationCurrent(generation, scope)
			if current && snapshotErr == nil {
				a.apply(snapshot)
			}
			if err == nil && editor != nil {
				editor.open.Set(false)
				editor.clearDraft()
			}
			if !current {
				return
			}
			if err != nil && editor != nil && editor.open.Peek() {
				editor.failure.Set(err.Error())
				return
			}
			if err == nil {
				err = snapshotErr
			}
			if err != nil {
				if a.sessionID == id {
					a.notification(toastError, err.Error())
				}
				if side := a.sideComposers[id]; side != nil {
					side.setFailure(err.Error())
				}
			}
		}
	})
}

func (a *composerController) goalTrigger() {
	if a.sessionID == "" {
		return
	}
	ui.Show(func() bool {
		a.transcriptUpdates().Get()
		s := a.currentSession()
		return s.ID != "" && !s.ManagedExecution() && !s.Archived && s.Goal == nil && !s.PlanMode
	}, func() {
		pending := a.goalPending(a.sessionID)
		inlineIconButton("goal", a.controlLabel("Start a goal")).Key("goal-create:" + a.sessionID).
			Disabled(func() bool {
				a.transcriptUpdates().Get()
				session := a.currentSession()
				return pending() || !a.state.HasSessionModel(session.ID) || session.Status == contracts.Working || session.Status == contracts.AwaitingInput || session.RunningSubagents > 0
			}).OnClick(func() { a.openGoalEditor(a.sessionID) })
	})
}

func (a *App) goalPending(sessionID string) func() bool {
	return func() bool {
		a.transcriptUpdates().Get()
		return a.goalActions[sessionID]
	}
}

func (a *App) liveGoalBanner(sessionID string) {
	a.drawGoalBanner(sessionID, func() contracts.Session {
		a.transcriptUpdates().Get()
		return a.sideSessionSnapshot(sessionID)
	})
	a.goalEditorView(sessionID)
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
				Role(ui.RoleStatus).Label(func() string { return a.t(goalHeaderLabel(goal())) }).
				Tooltip(func() string {
					current := goal()
					return strings.TrimSpace(strings.Join([]string{a.t(goalHeaderLabel(current)), a.goalUsageText(current), a.t(current.Reason)}, "\n"))
				})
			size := row.Size()
			row.Children(func() {
				ui.DynamicOn(func() contracts.GoalStatus { return goal().Status }, func(status contracts.GoalStatus) {
					icon(goalGlyph(status), 13)
				})
				ui.Show(func() bool { return size.Get().Width >= 480 }, func() {
					ui.Text(func() string { return a.t(goalHeaderLabel(goal())) }).
						Style(style.MinWidth(0), style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall)), style.FontWeight(500))
				})
				ui.Text(func() string { return goal().Objective }).Key("goal-objective:"+sessionID).
					Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall))).TooltipTruncated()
				ui.Dynamic(func() {
					current := goal()
					key := "goal-duration:" + sessionID
					var value func() string
					if current.TokenBudget == nil {
						value = liveDuration(current.Running(), func(now time.Time) string {
							return i18n.Duration(a.state.Settings.General.Language, goalElapsed(current, now))
						})
					} else {
						key = "goal-usage:" + sessionID
						value = func() string {
							return fmt.Sprintf("%s / %s", compactUsage(current.TokensUsed), compactUsage(*current.TokenBudget))
						}
					}
					ui.Text(value).Key(key).Tooltip(func() string { return a.goalUsageText(current) }).
						Style(style.NoShrink(true), style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.FontFeatures("tnum"))
				})
				ui.Show(func() bool { return !read().Archived }, func() {
					pending := a.goalPending(sessionID)
					action := func(kind contracts.GoalAction) {
						a.updateGoal(contracts.UpdateGoal{Action: kind, SessionID: sessionID, ID: goalID}, nil)
					}
					inlineIconButton("trash-bin-minimalistic", tr("Clear goal")).Key("goal-clear:" + sessionID).Disabled(pending).OnClick(func() { action(contracts.GoalClear) })
					ui.DynamicOn(func() contracts.GoalStatus { return goal().Status }, func(status contracts.GoalStatus) {
						switch status {
						case contracts.GoalActive:
							inlineIconButton("action-pause", tr("Pause goal")).Key("goal-toggle:" + sessionID).Disabled(pending).OnClick(func() { action(contracts.GoalPause) })
						case contracts.GoalPaused, contracts.GoalBlocked, contracts.GoalUsageLimited:
							inlineIconButton("action-play", tr("Resume goal")).Key("goal-toggle:" + sessionID).Disabled(func() bool {
								s := read()
								return pending() || !a.state.HasSessionModel(s.ID) || s.PlanMode || s.Status == contracts.Working || s.Status == contracts.AwaitingInput
							}).OnClick(func() { action(contracts.GoalResume) })
						}
					})
					inlineIconButton("pen", tr("Edit goal")).Key("goal-edit:" + sessionID).Disabled(pending).OnClick(func() { a.openGoalEditor(sessionID) })
				})
			})
		})
	})
}
