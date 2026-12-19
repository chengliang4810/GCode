package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type mobileGoalReview struct {
	owner                   *link
	sessionID, goalID       string
	revision                uint64
	original, initialBudget string
	open, busy              *ui.Signal[bool]
	draft, budget, failure  *ui.Signal[string]
}

func (a *app) mobileGoal() *mobileGoalReview {
	r := a.goalReview
	if r == nil || r.owner != nil && (r.owner != a.link || r.sessionID != a.openSession || a.drafting || a.screen != screenTranscript) {
		a.goalReview = &mobileGoalReview{
			open: ui.NewSignal(false), busy: ui.NewSignal(false), draft: ui.NewSignal(""), budget: ui.NewSignal(""), failure: ui.NewSignal(""),
		}
	}
	return a.goalReview
}

func (a *app) goalTrigger(k tokens) {
	if a.drafting {
		return
	}
	session, ok := a.link.session(a.openSession)
	if !ok || session.Goal != nil || session.ManagedExecution() || session.Archived || session.PlanMode {
		return
	}
	blocked := !a.link.connected() || session.Status == contracts.Working || session.Status == contracts.AwaitingInput || session.RunningSubagents > 0
	composerFooterAction(k, a.t("Start a goal")).Key("goal-create").Style(s.NoShrink(true)).Disabled(blocked).
		Children(func() {
			ui.Icon(icon("tag")).Style(s.Width(k.ComposerIcon), s.Height(k.ComposerIcon), s.TextColor(k.Muted)).AccessHidden(true)
		}).
		OnClick(a.openMobileGoal)
}

func (a *app) openMobileGoal() {
	session, ok := a.link.session(a.openSession)
	if !ok || session.Archived || session.ManagedExecution() {
		return
	}
	r := a.mobileGoal()
	r.owner, r.sessionID = a.link, session.ID
	r.goalID, r.revision, r.original, r.initialBudget = "", 0, "", ""
	if goal := session.Goal; goal != nil {
		r.goalID, r.revision, r.original = goal.ID, goal.Revision, goal.Objective
		if goal.TokenBudget != nil {
			r.initialBudget = strconv.FormatInt(*goal.TokenBudget, 10)
		}
	}
	r.failure.Set("")
	r.draft.Set(r.original)
	r.budget.Set(r.initialBudget)
	r.open.Set(true)
}

func (a *app) goalAction(command contracts.UpdateGoal) {
	r := a.mobileGoal()
	if !r.open.Peek() || r.busy.Peek() || r.owner == nil {
		return
	}
	l := r.owner
	l.mu.Lock()
	client, ctx := l.client, l.conn
	l.mu.Unlock()
	if client == nil || ctx == nil || ctx.Err() != nil {
		r.failure.Set(a.t("Not connected to a host."))
		return
	}
	r.busy.Set(true)
	r.failure.Set("")
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		err := client.UpdateGoal(ctx, command)
		a.update(func() {
			r.busy.Set(false)
			if a.goalReview != r || l != a.link || a.openSession != command.SessionID || a.screen != screenTranscript || a.drafting {
				return
			}
			if err != nil {
				r.failure.Set(a.describe(err))
				return
			}
			r.open.Set(false)
		})
	})
}

func (a *app) saveMobileGoal() {
	r := a.mobileGoal()
	input := contracts.GoalInput{Objective: strings.TrimSpace(r.draft.Peek())}
	if text := strings.TrimSpace(r.budget.Peek()); text != "" {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil || n < 1 {
			r.failure.Set(a.t("Enter a positive token budget or leave it blank."))
			return
		}
		input.TokenBudget = &n
	}
	if err := input.Validate(); err != nil {
		r.failure.Set(a.t("The goal must contain 1 to 4000 characters."))
		return
	}
	if r.goalID == "" {
		a.goalAction(contracts.UpdateGoal{Action: contracts.GoalSet, SessionID: r.sessionID, Goal: &input})
		return
	}
	edit := contracts.GoalEditInput{Objective: input.Objective, TokenBudget: input.TokenBudget, ExpectedRevision: r.revision}
	a.goalAction(contracts.UpdateGoal{Action: contracts.GoalEdit, SessionID: r.sessionID, ID: r.goalID, GoalEdit: &edit})
}

func (a *app) mobileGoalSheet(k tokens) {
	r := a.mobileGoal()
	changed := func() bool {
		return strings.TrimSpace(r.draft.Get()) != r.original || strings.TrimSpace(r.budget.Get()) != r.initialBudget
	}
	current := func() *contracts.SessionGoal {
		a.hostRevision.Get()
		session, ok := a.link.session(r.sessionID)
		if !ok || session.Goal == nil || session.Goal.ID != r.goalID {
			return nil
		}
		return session.Goal
	}
	action := func(kind contracts.GoalAction) {
		a.goalAction(contracts.UpdateGoal{Action: kind, SessionID: r.sessionID, ID: r.goalID})
	}
	phoneBottomSheet(k, r.open, a.t("Goal"), func() {
		viewport := ui.Current().Size()
		title := "Start a goal"
		if r.goalID != "" {
			title = "Edit goal"
		}
		phoneBar(k, barOptions{
			Title: a.t(title),
			Leading: func() {
				barIconBase(k, "close", a.t("Close"), false).Key("goal-close").Disabled(r.busy.Get).OnClick(func() { r.open.Set(false) })
			},
			Trailing: func() {
				if r.goalID != "" {
					barIconBase(k, "trash-bin-minimalistic", a.t("Clear goal"), false).Key("goal-clear").Disabled(r.busy.Get).OnClick(func() { action(contracts.GoalClear) })
				}
			},
		})
		ui.ScrollView().Key("goal-body").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(k.PagePadding), s.Gap(k.GapSmall)).Children(func() {
				ui.Dynamic(func() {
					if goal := current(); goal != nil {
						cardNote(k, a.t(composerGoalLabel(goal))+" · "+a.goalUsage(goal), k.Muted)
						if goal.Reason != "" && goal.Reason != "Token budget reached." && goal.Reason != "Paused by the user." {
							cardNote(k, a.t(goal.Reason), k.Text)
						}
					}
				})
				ui.Text(a.t("Goal objective"))
				ui.TextArea(r.draft).Key("goal-editor-input").Label(a.t("Goal objective")).Style(s.Width(s.Fill), s.Height(func() float32 {
					return max(k.RowHeight*2, min(k.RowHeight*5, viewport.Get().Height*.2))
				})).Disabled(r.busy.Get)
				card(k, func() {
					cardFieldSignal(k, a.t("Token budget (optional)"), "", r.budget, a.t("Unlimited"), false, nil).Key("goal-editor-budget").Disabled(r.busy.Get)
				})
				ui.DynamicOn(r.failure.Get, func(message string) {
					if message != "" {
						cardNote(k, message, k.Danger)
					}
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Padding(k.PagePadding), s.Align(s.Center), s.Gap(k.GapSmall), s.NoShrink(true), s.Wrap(true)).Children(func() {
			ui.Dynamic(func() {
				goal := current()
				if goal == nil {
					return
				}
				switch goal.Status {
				case contracts.GoalActive:
					actionButton(k, actionOptions{Label: a.t("Pause goal"), OnClick: func() { action(contracts.GoalPause) }}).Key("goal-toggle").Disabled(r.busy.Get)
				case contracts.GoalPaused, contracts.GoalBlocked, contracts.GoalUsageLimited:
					actionButton(k, actionOptions{Label: a.t("Resume goal"), OnClick: func() { action(contracts.GoalResume) }}).Key("goal-toggle").Disabled(func() bool {
						a.hostRevision.Get()
						session, ok := a.link.session(r.sessionID)
						return r.busy.Get() || changed() || !ok || session.PlanMode || session.Status == contracts.Working || session.Status == contracts.AwaitingInput
					})
				}
			})
			ui.Spacer().Style(s.Grow(1))
			ui.DynamicOn(func() string {
				if r.goalID == "" {
					return "Create goal"
				}
				if goal := current(); goal != nil && (goal.Status == contracts.GoalComplete || goal.Status == contracts.GoalBudgetLimited) {
					text := strings.TrimSpace(r.budget.Get())
					limit, err := strconv.ParseInt(text, 10, 64)
					if text == "" || err == nil && limit > goal.TokensUsed {
						return "Save and resume"
					}
				}
				return "Save goal"
			}, func(label string) {
				actionButton(k, actionOptions{Label: a.t(label), Primary: true, OnClick: a.saveMobileGoal}).Key("goal-editor-save").Disabled(func() bool {
					return r.busy.Get() || !changed() || strings.TrimSpace(r.draft.Get()) == ""
				})
			})
		})
	})
}

func (a *app) goalUsage(goal *contracts.SessionGoal) string {
	used := strconv.FormatInt(goal.TokensUsed, 10)
	if goal.TokenBudget != nil {
		used += " / " + strconv.FormatInt(*goal.TokenBudget, 10)
	}
	if goal.UnknownUsageCount > 0 {
		return a.t("At least %s Token. Usage incomplete.", used)
	}
	return a.t("%s Token used", used)
}

func (a *app) goalReading(goal *contracts.SessionGoal) func() string {
	if goal.TokenBudget != nil {
		return func() string {
			return i18n.CompactTokens(goal.TokensUsed) + " / " + i18n.CompactTokens(*goal.TokenBudget)
		}
	}
	if !goal.Running() || goal.ActiveSince == nil {
		return func() string { return i18n.Duration(a.language, goal.TimeUsedMS) }
	}
	display := a.workingDisplay(conversationStatus{
		Phase:     a.t("Active goal"),
		Since:     goal.ActiveSince.Add(-time.Duration(goal.TimeUsedMS) * time.Millisecond),
		activeRun: contracts.Run{DurationMS: goal.TimeUsedMS},
	})
	if display.elapsed == nil {
		return func() string { return i18n.Duration(a.language, goal.TimeUsedMS) }
	}
	return display.elapsed.Get
}
