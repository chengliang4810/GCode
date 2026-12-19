package engine

import (
	"gcode/internal/contracts"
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
	settleGoalTime(goal, lastSeen)
	goal.Status = contracts.GoalPaused
	goal.Reason = "The host restarted. Resume the goal to continue."
	goal.Revision++
	return true
}

// reconcileSessionLocked 恢复刚载入的会话，而不重新执行可能已发生的副作用。
// 启动载入与离线盘重新挂载必须使用同一规则，避免留下无实际执行者的运行状态。
func (e *Engine) reconcileSessionLocked(sessionID string) {
	index := e.sessionIndex(sessionID)
	if index < 0 {
		return
	}
	dirty := queue.RestoreFollowUps(e.state.Queue, sessionID)
	session := &e.state.Sessions[index]
	if session.ModelRetry != nil {
		session.ModelRetry = nil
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
	for i := range e.state.Runs {
		run := &e.state.Runs[i]
		if run.SessionID != sessionID {
			continue
		}
		// A stopping run lost its executor when the host stopped, so it settles
		// the same way a running one does instead of waiting for a stop that
		// will never arrive.
		if run.Status == contracts.RunStatusRunning || run.Status == contracts.RunStatusStopping {
			run.Status = contracts.RunStatusInterrupted
			run.FinishReason = "engineRestarted"
			dirty = true
		}
	}
	for i := range e.state.Terminals {
		terminal := &e.state.Terminals[i]
		if terminal.SessionID == sessionID && terminal.Status == "running" {
			terminal.Status = "interrupted"
			dirty = true
		}
	}
	dirty = settleJournalMessages(e.state.Messages[sessionID]) || dirty
	history := closeInterruptedCalls(e.history[sessionID])
	if len(history) != len(e.history[sessionID]) {
		dirty = true
	}
	e.history[sessionID] = history
	executionContext := closeInterruptedCalls(e.context[sessionID])
	if len(executionContext) != len(e.context[sessionID]) {
		dirty = true
	}
	e.context[sessionID] = executionContext
	if dirty {
		e.markSessionDirtyLocked(sessionID)
	}
}

func settleJournalMessages(messages []contracts.Message) bool {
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
