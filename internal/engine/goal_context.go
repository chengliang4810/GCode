package engine

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

var errGoalContextFit = errors.New("required goal context does not fit the model")

func (e *Engine) recoverGoalContextLocked(sessionID string, run *activeRun, goal *contracts.SessionGoal, runErr error, now time.Time) bool {
	if e.closed || !goal.Running() || goal.Phase != contracts.GoalWorking || runErr == nil || errors.Is(runErr, errGoalStorage) {
		return false
	}
	exhausted := errors.Is(runErr, agent.ErrContextBudget) || model.IsContextOverflow(runErr)
	if run.goalOverflowTokens == 0 && !exhausted && !errors.Is(runErr, errGoalContextFit) {
		return false
	}
	if run.goalRebuilding != 0 || errors.Is(runErr, errGoalContextFit) {
		waitGoal(goal, now, contracts.GoalWaitContext, nil, "The required goal context still exceeds the selected model's window. Choose a model with more context or revise the input.")
	} else {
		checkpoint := e.goalCheckpointLocked(run.goal)
		checkpoint.OverflowTokens = run.goalOverflowTokens
		if checkpoint.OverflowTokens == 0 {
			checkpoint.OverflowTokens = agent.EstimateContextTokens(model.Request{History: e.context[sessionID]})
		}
		checkpoint.OverflowTokens = max(1, checkpoint.OverflowTokens)
		e.setGoalCheckpointLocked(sessionID, checkpoint)
		waitGoal(goal, now, contracts.GoalWaitRetry, &now, "Rebuilding the execution context from saved requirements and results.")
	}
	e.logGoalScheduleLocked(sessionID, goal, "context_recovery")
	return true
}

// Read the committed conversation, since a compaction can omit earlier inputs
// from the current model view. The original transcript remains intact.
func goalRecoveryContext(goal *contracts.SessionGoal, history []model.Message) []model.Message {
	var rebuilt []model.Message
	scoped := goalScopedHistory(goal, history)
	for _, entry := range scoped {
		if entry.UserInput && entry.GoalInputID == goal.InitialInputID {
			entry.ContextUsage = nil
			rebuilt = append(rebuilt, entry)
		}
	}
	evidence, _ := goalEvidence(scoped)
	evidence = slices.DeleteFunc(evidence, func(item goalEvidenceItem) bool {
		return item.Kind == "user input" || item.Kind == "scope note"
	})
	if len(evidence) != 0 {
		encoded, _ := json.Marshal(evidence)
		rebuilt = append(rebuilt, model.Message{
			Role: "user", GoalInputID: goal.InitialInputID,
			Text: "Saved goal results (JSON evidence from before context recovery):\n" + string(encoded),
		})
	}
	return rebuilt
}

func goalScopedHistory(goal *contracts.SessionGoal, history []model.Message) []model.Message {
	var scoped []model.Message
	owned := false
	for _, entry := range history {
		if entry.UserInput || entry.Role == "assistant" {
			owned = entry.GoalInputID == goal.InitialInputID
		}
		if !owned && entry.GoalInputID != goal.InitialInputID {
			continue
		}
		scoped = append(scoped, entry)
	}
	return scoped
}

func goalUserRequirements(goal *contracts.SessionGoal, history []model.Message) []string {
	var requirements []string
	for _, entry := range history {
		if entry.UserInput && entry.GoalInputID == goal.InitialInputID {
			requirements = append(requirements, entry.Text)
		}
	}
	return requirements
}

func goalEvidencePage(history []model.Message, after int) ([]goalEvidenceItem, *int) {
	const pageMessages = 12
	start := min(after, len(history))
	end := start + min(pageMessages, len(history)-start)
	page, _ := goalEvidence(history[start:end])
	for i := range page {
		if page[i].Message != 0 {
			page[i].Message += start
		}
	}
	if end < len(history) {
		return page, &end
	}
	return page, nil
}
