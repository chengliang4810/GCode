package main

import (
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/transcript"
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
			next, active := -1, -1
			for k, item := range block.Todos {
				if item.Status == "completed" {
					continue
				}
				if next < 0 {
					next = k
				}
				if active < 0 && item.Status == "in_progress" {
					active = k
				}
			}
			// An empty or completed write also replaces the previous list.
			if next < 0 {
				return transcript.Row{}
			}
			if active >= 0 {
				next = active
			}
			row, _ := transcript.RowOf(block, false)
			row.ID = message.ID + ":" + block.ID
			row.Detail += " · " + block.Todos[next].Text
			return row
		}
	}
	return transcript.Row{}
}

func (a *app) composerProgress(c *ui.Context, k tokens, status conversationStatus) {
	if status.Todo.Label != "" {
		a.stepRow(c.Key("composer-todo"), k, status.Todo, stepStandalone)
	}
	if goal := status.Goal; goal != nil {
		label := a.t(composerGoalLabel(goal.Status))
		glyph := "checklist"
		var motion stepMotion
		switch goal.Status {
		case contracts.GoalActive, contracts.GoalVerifying:
			motion = stepMotionPending
		case contracts.GoalPaused:
			glyph = "stop"
		case contracts.GoalResumePending:
			glyph = "clock-circle"
		case contracts.GoalComplete:
			glyph = "check"
		case contracts.GoalBudgetLimited:
			glyph = "danger-triangle"
		}
		body := goal.Objective
		if goal.Status == contracts.GoalBudgetLimited {
			body = label + "\n\n" + body
		}
		stepRow(c.Key("composer-goal:"+goal.ID), k, stepOptions{
			Glyph: icon(glyph), Motion: motion, Detail: goal.Objective, Body: body,
			Accessible: label + ": " + goal.Objective,
		})
	}
}

func composerGoalLabel(status contracts.GoalStatus) string {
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
		return "Goal"
	}
}
