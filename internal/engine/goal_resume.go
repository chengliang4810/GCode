package engine

import (
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func pauseGoal(goal *contracts.SessionGoal, reason string) {
	resume := goalResumePhase(goal)
	goal.Status, goal.Phase, goal.Wait = contracts.GoalPaused, "", &contracts.GoalWait{ResumePhase: resume}
	goal.ResumeRequestID, goal.Reason = "", reason
	settleGoalTime(goal, time.Now())
}

func (e *Engine) pauseArchivedGoalLocked(session *contracts.Session) goalScope {
	goal := session.Goal
	if goal == nil || goal.Status != contracts.GoalActive {
		return goalScope{}
	}
	reason := "Paused when the conversation was archived."
	if goal.Phase == contracts.GoalQueued && goal.Reason != "" {
		reason = goal.Reason
	}
	pauseGoal(goal, reason)
	if e.runs[session.ID] == nil && session.Status == contracts.AwaitingInput {
		session.Status = contracts.Idle
	}
	return goalScope{session.ID, goal.ID}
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
	if e.reconcileGoalEffectsLocked(session.ID, previous) {
		e.markSessionDirtyLocked(session.ID)
	}
	scope := goalScope{session.ID, previous.ID}
	todos := agent.CurrentTodos(e.history[session.ID], previous.InitialInputID)
	ready, blocked := e.goalStepsLocked(scope, todos)
	if len(ready) == 0 && (blocked.kind == contracts.GoalWaitInput || blocked.kind == contracts.GoalWaitTask) {
		waitGoal(previous, time.Now(), blocked.kind, nil, blocked.reason)
		if blocked.kind == contracts.GoalWaitInput {
			e.state.Sessions[e.sessionIndex(session.ID)].Status = contracts.AwaitingInput
		}
		if err := e.persistLocked(session.ID); err != nil {
			return err
		}
		e.publishLocked(contracts.Event{Kind: "goal.changed", SessionID: session.ID})
		return nil
	}
	goal := previous.Clone()
	goal.Phase, goal.Wait, goal.ResumeRequestID = goalResumePhase(goal), nil, ""
	goal.Reason = ""
	if len(ready) != 0 {
		goal.Phase, goal.NextAction = contracts.GoalWorking, ready[0].Text
	}
	goal.UpdatedAt = time.Now()
	history, executionContext := e.history[session.ID], e.context[session.ID]
	memory, hadMemory := e.contextMemories[session.ID]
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
			if len(ready) == 0 {
				if next := firstUnfinishedTodo(todos); next != "" {
					goal.NextAction = next
				}
			}
			if e.goalCheckpointLocked(goalScope{session.ID, goal.ID}).OverflowTokens > 0 {
				e.context[session.ID] = goalRecoveryContext(goal, history)
				delete(e.contextMemories, session.ID)
			}
			message := model.Message{Role: "user", Text: goalContinuation(goal), GoalInputID: goal.InitialInputID}
			e.history[session.ID] = append(history, checkpoint, message)
			e.context[session.ID] = append(e.context[session.ID], checkpoint, message)
		}
	}
	if err := e.startLocked(session, previous.ResumeRequestID); err != nil {
		e.state.Sessions[index].Goal = previous
		e.history[session.ID], e.context[session.ID] = history, executionContext
		if hadMemory {
			e.contextMemories[session.ID] = memory
		}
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

func (e *Engine) acceptGoalInputLocked(sessionID string, goal *contracts.SessionGoal) {
	if goal == nil || goal.Status != contracts.GoalActive || goal.Phase == contracts.GoalQueued {
		return
	}
	e.recheckGoalPrerequisitesLocked(sessionID, goal)
	e.resetGoalAttemptsLocked(goalScope{sessionID, goal.ID})
	if goal.Phase == contracts.GoalWaiting || goal.Phase == contracts.GoalVerifying {
		goal.Phase, goal.Wait, goal.RetryAttempts = contracts.GoalWorking, nil, 0
		goal.InvalidVerifications = 0
		goal.Reason = ""
	}
}

func (e *Engine) recheckGoalPrerequisitesLocked(sessionID string, goal *contracts.SessionGoal) {
	if checkpoint, changed := agent.RecheckGoalTodos(e.history[sessionID], goal.InitialInputID); changed {
		e.history[sessionID] = append(e.history[sessionID], checkpoint)
		e.context[sessionID] = append(e.context[sessionID], checkpoint)
	}
}
