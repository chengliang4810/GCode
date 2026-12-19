package contracts

import (
	"fmt"
	"slices"
)

type PlanStep struct {
	Text   string `json:"step"`
	Status string `json:"status"`
}

type PlanProgress struct {
	Explanation string     `json:"explanation,omitempty"`
	Plan        []PlanStep `json:"plan"`
}

func (p PlanProgress) Counts() (completed, current int) {
	current = -1
	for i, step := range p.Plan {
		if step.Status == "completed" {
			completed++
			continue
		}
		if current < 0 || step.Status == "in_progress" {
			current = i
		}
	}
	return completed, current
}

func (p PlanProgress) Summary() string {
	done, _ := p.Counts()
	return fmt.Sprintf("%d/%d", done, len(p.Plan))
}

func (t *ToolCall) CompletedPlan() *PlanProgress {
	if t == nil || t.Kind != ToolTodo || t.Status != "completed" || t.IsError {
		return nil
	}
	return t.Progress
}

func LatestProgress(messages []Message) (string, *PlanProgress) {
	for _, message := range slices.Backward(messages) {
		if message.Role != "assistant" {
			continue
		}
		for _, block := range slices.Backward(message.Blocks) {
			if plan := block.Tool.CompletedPlan(); plan != nil {
				return message.ID + ":" + block.ID, plan
			}
		}
	}
	return "", nil
}
