package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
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
				if next < 0 || block.Todos[next].Status == "waiting" && item.Status != "waiting" {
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
			row.Detail += " — " + block.Todos[next].Text
			return row
		}
	}
	return transcript.Row{}
}

func (a *app) composerProgress(k tokens, status conversationStatus) {
	c := ui.Current()
	if status.Todo.Label != "" {
		// TODO(mygo 1.0): stepRow no longer takes a context: give the key to the element it makes with .Key
		a.stepRow(k, status.Todo, stepStandalone)
	}
	if goal := status.Goal; goal != nil {
		label := a.t(composerGoalLabel(goal))
		glyph := "checklist"
		var motion stepMotion
		switch {
		case goal.Running():
			motion = stepMotionPending
		case goal.Status == contracts.GoalPaused:
			glyph = "stop"
		case goal.Phase == contracts.GoalQueued || goal.Phase == contracts.GoalWaiting:
			glyph = "clock-circle"
		case goal.Status == contracts.GoalComplete:
			glyph = "check"
		}
		progress, retry := i18n.GoalTiming(a.language, goal, time.Now())
		body := []string{goal.Objective, label}
		for _, line := range []string{retry, goal.Reason, progress, goal.LastProgress} {
			if line != "" {
				body = append(body, line)
			}
		}
		if goal.NextAction != "" {
			body = append(body, a.t("Next: ")+goal.NextAction)
		}
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		stepRow(c.Key("composer-goal:"+goal.ID), k, stepOptions{
			Glyph: icon(glyph), Motion: motion, Detail: goal.Objective, Body: strings.Join(body, "\n"),
			Accessible: label + ": " + goal.Objective,
		})
	}
}

func composerGoalLabel(goal *contracts.SessionGoal) string {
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
