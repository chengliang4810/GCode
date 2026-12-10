package engine

import (
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func withdrawGoalResume(goal *contracts.SessionGoal) {
	goal.Status, goal.Phase, goal.Wait = contracts.GoalPaused, "", nil
	goal.ResumeRequestID, goal.UpdatedAt = "", time.Now()
}

func (e *Engine) goalResumeBusyLocked(sessionID string) bool {
	if e.runs[sessionID] != nil {
		return true
	}
	// An ordinary worker can settle before its background child returns.
	// Let that worker consume the result under its original task ownership.
	for _, run := range e.runs {
		if run.subagent != nil && run.subagent.parentSessionID == sessionID && run.goal.id == "" {
			return true
		}
	}
	return false
}

// startPendingGoalLocked runs at an idle boundary under the engine lock.
// Previously accepted queue entries get their ordinary run before the goal.
func (e *Engine) startPendingGoalLocked(session contracts.Session) error {
	if started, err := e.handoffNextQueuedLocked(session.ID, false); started {
		return err
	}
	previous := session.Goal
	goal := previous.Clone()
	goal.Phase, goal.Wait, goal.ResumeRequestID = goalResumePhase(goal), nil, ""
	goal.Reason = ""
	goal.UpdatedAt = time.Now()
	history, executionContext := e.history[session.ID], e.context[session.ID]
	index := e.sessionIndex(session.ID)
	session.Goal, e.state.Sessions[index].Goal = goal, goal
	if goal.InitialInputID == "" {
		// Wait for the creating turn to finish writing its execution context.
		goal.InitialInputID = id("input")
		e.appendTaskInputLocked(session, model.Message{
			Role: "user", Text: goal.Objective, UserInput: true,
			InputIDs: []string{goal.InitialInputID},
		})
	} else {
		if goal.Phase == contracts.GoalWorking {
			todos, checkpoint := agent.ResumeGoalTodos(history, goal.InitialInputID)
			if next := firstUnfinishedTodo(todos); next != "" {
				goal.NextAction = next
			}
			message := model.Message{Role: "user", Text: goalContinuation(goal)}
			e.history[session.ID] = append(history, checkpoint, message)
			e.context[session.ID] = append(executionContext, checkpoint, message)
		}
	}
	if err := e.startLocked(session, previous.ResumeRequestID); err != nil {
		e.state.Sessions[index].Goal = previous
		e.history[session.ID], e.context[session.ID] = history, executionContext
		return err
	}
	return nil
}

// Handle a queued goal without waiting for the scheduler's next tick.
func (e *Engine) settlePendingGoalResumeLocked(sessionID string, handoffErr error) {
	index := e.sessionIndex(sessionID)
	if e.closed || index < 0 {
		return
	}
	session := e.state.Sessions[index]
	if session.Goal == nil || session.Goal.Status != contracts.GoalActive || session.Goal.Phase != contracts.GoalQueued || session.Archived {
		return
	}
	if handoffErr == nil {
		if e.goalResumeBusyLocked(sessionID) {
			return
		}
		handoffErr = e.startPendingGoalLocked(session)
		if handoffErr == nil {
			return
		}
	}
	e.deferGoalAdmissionLocked(sessionID, handoffErr, time.Now())
}

func acceptGoalInput(goal *contracts.SessionGoal) {
	if goal != nil && goal.Status == contracts.GoalActive && goal.Phase == contracts.GoalWaiting {
		goal.Phase, goal.Wait, goal.RetryAttempts = contracts.GoalWorking, nil, 0
		goal.InvalidVerifications = 0
		goal.Reason = ""
	}
}
