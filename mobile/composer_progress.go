package main

import (
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/transcript"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func composerTodo(messages []contracts.Message) transcript.Row {
	id, progress := contracts.LatestProgress(messages)
	if progress == nil {
		return transcript.Row{}
	}
	_, next := progress.Counts()
	if next < 0 {
		return transcript.Row{}
	}
	return transcript.Row{ID: id, Kind: transcript.KindTool, Glyph: "checklist", Label: "Todo", Status: transcript.StatusDone,
		Detail: progress.Summary() + " — " + progress.Plan[next].Text, Body: transcript.TodoBody(progress.Plan)}
}

func (a *app) composerProgress(k tokens, status func() conversationStatus) {
	type todoView struct {
		row   transcript.Row
		since time.Time
	}
	ui.DynamicOn(func() todoView {
		current := status()
		return todoView{current.Todo, current.Since}
	}, func(todo todoView) {
		if todo.row.Label != "" {
			a.stepRow(k, todo.row, stepStandalone, todo.since)
		}
	})
	type goalView struct {
		goal                *contracts.SessionGoal
		editable, connected bool
	}
	ui.DynamicOn(func() goalView {
		current := status()
		if current.Goal == nil {
			return goalView{}
		}
		return goalView{goal: current.Goal, editable: current.GoalEditable, connected: a.link.connected()}
	}, func(view goalView) {
		goal := view.goal
		if goal == nil {
			return
		}
		glyph := "tag"
		var motion stepMotion
		var start time.Time
		switch goal.Status {
		case contracts.GoalActive:
			motion = stepMotionPending
			if goal.ActiveSince != nil {
				start = *goal.ActiveSince
			}
		case contracts.GoalPaused:
			glyph = "stop"
		case contracts.GoalComplete:
			glyph = "check"
		case contracts.GoalUsageLimited:
			glyph = "clock-circle"
		case contracts.GoalBlocked, contracts.GoalBudgetLimited:
			glyph = "danger-triangle"
		}
		label := a.t(composerGoalLabel(goal))
		body := strings.TrimSpace(strings.Join([]string{goal.Objective, label, a.goalUsage(goal), a.t(goal.Reason)}, "\n"))
		ui.Row().Key("composer-goal:"+goal.ID).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(k.GapSmall)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				stepRow(k, stepOptions{
					Glyph: icon(glyph), Motion: motion, Detail: goal.Objective, Body: body, Accessible: label + ": " + goal.Objective, Start: start,
				})
			})
			ui.Text(a.goalReading(goal)).Key("goal-usage:"+goal.ID).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.FontFeatures("tnum"), s.SingleLine(true))
			if view.editable {
				barIconBase(k, "pen", a.t("Edit goal"), !view.connected).Key("goal-edit").OnClick(a.openMobileGoal)
			}
		})
	})
}

func composerGoalLabel(goal *contracts.SessionGoal) string {
	switch goal.Status {
	case contracts.GoalPaused:
		return "Paused goal"
	case contracts.GoalComplete:
		return "Completed goal"
	case contracts.GoalBlocked:
		return "Blocked goal"
	case contracts.GoalUsageLimited:
		return "Usage limit reached"
	case contracts.GoalBudgetLimited:
		return "Token budget reached"
	default:
		return "Active goal"
	}
}
