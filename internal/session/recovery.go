package session

import (
	"gcode/internal/contracts"
	"gcode/internal/model"
	goals "gcode/internal/session/goal"
	"gcode/internal/session/queue"
)

func pauseRecoveredGoal(goal *contracts.SessionGoal) bool {
	if goal == nil || goal.Status != contracts.GoalActive {
		return false
	}
	lastSeen := goal.LastSeenAt
	if lastSeen.IsZero() {
		lastSeen = goal.UpdatedAt
	}
	if goal.ActiveSince != nil && lastSeen.Before(*goal.ActiveSince) {
		lastSeen = *goal.ActiveSince
	}
	goals.Settle(goal, lastSeen)
	goal.Status = contracts.GoalPaused
	goal.Reason = "The host restarted. Resume the goal to continue."
	goal.Revision++
	return true
}

func RecoverHeader(session *contracts.Session) bool {
	dirty := false
	if session.ModelRetry != nil || session.WaitingForStorage {
		session.ModelRetry, session.WaitingForStorage = nil, false
		dirty = true
	}
	if session.RunningSubagents != 0 {
		session.RunningSubagents = 0
		dirty = true
	}
	dirty = pauseRecoveredGoal(session.Goal) || dirty
	if session.Status == contracts.Working || session.Status == contracts.AwaitingInput {
		session.Status = contracts.Idle
		session.LastOutcome = "interrupted"
		dirty = true
	}
	return dirty
}

func (t *Transcript) Recover(state *contracts.Snapshot, index int) bool {
	session := &state.Sessions[index]
	sessionID := session.ID
	interrupted := session.Status == contracts.Working || session.Status == contracts.AwaitingInput
	dirty := RecoverHeader(session)
	if session.ManagedExecution() {
		count := len(state.Queue)
		state.Queue = queue.DiscardCoordinatorMessages(state.Queue, sessionID)
		dirty = dirty || len(state.Queue) != count
	}
	for i := range state.Runs {
		run := &state.Runs[i]
		if run.SessionID != sessionID {
			continue
		}
		if run.Status == contracts.RunStatusRunning || run.Status == contracts.RunStatusStopping {
			run.Status = contracts.RunStatusInterrupted
			run.FinishReason = "engineRestarted"
			interrupted = true
			dirty = true
		}
	}
	dirty = queue.Settle(state, sessionID, interrupted) || dirty
	for i := range state.Terminals {
		terminal := &state.Terminals[i]
		if terminal.SessionID == sessionID && terminal.Status == "running" {
			terminal.Status = "interrupted"
			dirty = true
		}
	}
	dirty = SettleJournal(state.Messages[sessionID]) || dirty
	return t.Interrupt() || dirty
}

func (t *Transcript) Interrupt() bool {
	before, context := len(t.History), len(t.Context)
	t.History = CloseInterruptedCalls(t.History)
	t.Context = CloseInterruptedCalls(t.Context)
	return len(t.History) != before || len(t.Context) != context
}

func CloseInterruptedCalls(history []model.Message) []model.Message {
	pending := make(map[string]int)
	for i := range history {
		for _, call := range history[i].Calls {
			pending[call.ID] = i
		}
		if history[i].Role == "tool" {
			delete(pending, history[i].CallID)
		}
	}
	if len(pending) == 0 {
		return history
	}
	output := make([]model.Message, 0, len(history)+len(pending))
	for i := 0; i < len(history); i++ {
		output = append(output, history[i])
		if len(history[i].Calls) == 0 {
			continue
		}
		callIndex := i
		for i+1 < len(history) && history[i+1].Role == "tool" {
			i++
			output = append(output, history[i])
		}
		for _, call := range history[callIndex].Calls {
			if at, ok := pending[call.ID]; ok && at == callIndex {
				output = append(output, model.Message{Role: "tool", CallID: call.ID, IsError: true, Text: "Execution was interrupted before a result was recorded. Inspect current state before retrying side effects."})
			}
		}
	}
	return output
}

func SettleJournal(messages []contracts.Message) bool {
	dirty := false
	for i := range messages {
		if messages[i].Streaming {
			messages[i].Streaming = false
			dirty = true
		}
		for _, block := range messages[i].Blocks {
			if q := block.Question; q != nil && !q.Resolved {
				q.Resolved = true
				dirty = true
			}
			if tool := block.Tool; tool != nil && tool.Status == "running" {
				tool.Status = "interrupted"
				dirty = true
			}
			if child := block.Subagent; child != nil && child.Status == "running" {
				child.Status = "interrupted"
				child.Summary = "Execution was interrupted."
				dirty = true
			}
		}
	}
	return dirty
}
