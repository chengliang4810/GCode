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
	for i := len(messages) - 1; i >= 0; i-- {
		message := messages[i]
		if message.Role != "assistant" {
			continue
		}
		for j := len(message.Blocks) - 1; j >= 0; j-- {
			block := message.Blocks[j]
			if block.Kind != "todo" && block.Kind != "todos" {
				continue
			}
			next := -1
			for k, item := range block.Todos {
				if item.Status == "completed" {
					continue
				}
				if next < 0 {
					next = k
				}
				if item.Status == "in_progress" {
					next = k
					break
				}
			}
			// An empty or completed write also replaces the previous list.
			if next < 0 {
				return transcript.Row{}
			}
			row, _ := transcript.RowOf(block, false)
			row.ID = message.ID + ":" + block.ID
			row.Detail += " — " + block.Todos[next].Text
			return row
		}
	}
	return transcript.Row{}
}

func (a *app) composerProgress(k tokens, status conversationStatus) {
	ui.DynamicOn(func() transcript.Row {
		a.hostRevision.Get()
		if a.drafting || a.openSession == "" {
			return status.Todo
		}
		l := a.link
		l.mu.Lock()
		defer l.mu.Unlock()
		return composerTodo(l.historyMessagesLocked(a.openSession))
	}, func(todo transcript.Row) {
		if todo.Label != "" {
			a.stepRow(k, todo, stepStandalone, status.Since)
		}
	})
	type goalView struct {
		goal                *contracts.SessionGoal
		editable, connected bool
	}
	ui.DynamicOn(func() goalView {
		a.hostRevision.Get()
		if a.drafting || a.openSession == "" {
			return goalView{goal: status.Goal}
		}
		session, ok := a.link.session(a.openSession)
		if !ok || session.ManagedExecution() {
			return goalView{}
		}
		return goalView{goal: session.Goal, editable: !session.Archived, connected: a.link.connected()}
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
