package host

import (
	"errors"
	sessions "gcode/internal/session"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/model"
	goals "gcode/internal/session/goal"
)

func (e *Host) goalLocked(scope goals.Scope) *contracts.SessionGoal {
	index := e.state.SessionIndex(scope.SessionID)
	if index < 0 {
		return nil
	}
	goal := e.state.Sessions[index].Goal
	if goal == nil || goal.ID != scope.ID {
		return nil
	}
	return goal
}

func (e *Host) pauseArchivedGoalLocked(session *contracts.Session) goals.Scope {
	if !session.Goal.Running() {
		return goals.Scope{}
	}
	goals.SetStatus(session.Goal, contracts.GoalPaused, "Paused when the conversation was archived.", time.Now())
	return goals.Scope{SessionID: session.ID, ID: session.Goal.ID}
}

func (e *Host) stopGoalWorkLocked(scope goals.Scope) {
	for _, run := range e.runs {
		if run.Goal == scope {
			run.Stop()
		}
	}
	for _, owner := range e.sessionTools {
		for taskID, taskScope := range owner.goals {
			if taskScope == scope {
				_ = owner.tasks.Stop(taskID)
			}
		}
	}
}

func (e *Host) goalCommandLocked(command contracts.UpdateGoal) error {
	index := e.state.SessionIndex(command.SessionID)
	if index < 0 {
		return errors.New("select a conversation before managing its goal")
	}
	session := &e.state.Sessions[index]
	run := e.runs[session.ID]
	var runningGoalID string
	if run != nil {
		runningGoalID = run.Goal.ID
	}
	action, err := goals.Apply(session, command, run != nil, runningGoalID, time.Now())
	if err != nil || action == goals.None {
		return err
	}
	switch action {
	case goals.Start:
		display, refs, err := goals.Prepare(*command.Goal)
		if err != nil {
			return err
		}
		_, instructions, err := e.promptResourcesLocked(session.CWD, refs)
		if err != nil {
			return err
		}
		prompt := session.Goal.Objective
		if instructions != "" {
			prompt += "\n\n" + instructions
		}
		session.Goal.InitialInputID = e.journal.RecordInput(contracts.SendMessage{SessionID: session.ID, RequestID: command.RequestID, Text: display}, model.Message{Role: "user", UserInput: true, Text: prompt})
		start := *session
		initial := start.SetInitialTitle(start.Goal.Objective)
		if err := e.startLocked(start, command.RequestID); err != nil {
			return err
		}
		if initial {
			e.startNamingLocked(start, start.Goal.Objective)
		}
		return nil

	case goals.Resume:
		return e.resumeTurnLocked(*session, command.RequestID)
	}
	if err := e.persistLocked(session.ID); err != nil {
		if !retryableStorageError(err) || action != goals.Stop || command.Action != contracts.GoalPause || run == nil && !session.WaitingForStorage {
			return err
		}
		e.pendingSaveLocked(session.ID, true)
	}
	if action == goals.Stop {
		e.stopGoalWorkLocked(goals.Scope{SessionID: session.ID, ID: command.ID})
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventGoalChanged, SessionID: session.ID})
	return nil
}

func (e *Host) goalTextLocked(send contracts.SendMessage, checkout *gitworkspace.Checkout) (bool, error) {
	command, err := goals.Parse(send)
	if err != nil || command == nil {
		return err != nil, err
	}
	index := e.state.SessionIndex(send.SessionID)
	if send.SessionID != "" && index < 0 {
		return true, errors.New("session not found")
	}
	if command.Goal == nil {
		if index < 0 || e.state.Sessions[index].Goal == nil {
			return true, errors.New("no goal is set; use /goal <objective> to start one")
		}
		if command.Action == 0 {
			return true, nil
		}
		command.ID = e.state.Sessions[index].Goal.ID
		return true, e.goalCommandLocked(*command)
	}
	if index < 0 {
		rootID := ""
		if checkout != nil {
			rootID = checkout.StorageRootID
		}
		session, err := e.journal.Create(contracts.CreateSession{ProjectID: send.ProjectID}, rootID)
		if err != nil {
			return true, err
		}
		index, send.SessionID = e.state.SessionIndex(session.ID), session.ID
		if checkout != nil {
			checkout.Attach(&e.state, index)
		}
	}
	if send.ModelID != "" {
		if e.runs[send.SessionID] != nil {
			return true, errors.New("pause the current goal before replacing it")
		}
		e.state.Sessions[index].ModelID = send.ModelID
	}
	if send.ReasoningLevel != "" {
		e.state.Sessions[index].ReasoningLevel = send.ReasoningLevel
	}
	command.SessionID = send.SessionID
	return true, e.goalCommandLocked(*command)
}

func (e *Host) continueGoalLocked(run *sessions.Execution) []model.Message {
	g := e.goalLocked(run.Goal)
	if g == nil {
		return nil
	}
	return run.Continuation.Next(g, e.goalHasTasksLocked(run.Goal), time.Now())
}

func (e *Host) goalHasTasksLocked(scope goals.Scope) bool {
	for _, r := range e.runs {
		if r.Subagent != nil && r.Goal == scope {
			return true
		}
	}
	if owner := e.sessionTools[scope.SessionID]; owner != nil {
		for _, s := range owner.goals {
			if s == scope {
				return true
			}
		}
	}
	for _, row := range e.state.Queue {
		if row.SessionID == scope.SessionID && row.Steering() {
			return true
		}
	}
	return false
}

func (e *Host) finishGoalTurnLocked(run *sessions.Execution, err error) {
	g := e.goalLocked(run.Goal)
	if !g.Running() {
		return
	}
	now := time.Now()
	if err == nil && e.goalHasTasksLocked(run.Goal) {
		goals.Settle(g, now)
		return
	}
	status, reason := contracts.GoalPaused, "The run stopped before the goal was complete."
	if err != nil {
		reason = err.Error()
		switch model.ClassifyFailure(err).Reason {
		case "quota", "rate_limited":
			status = contracts.GoalUsageLimited
		}
	}
	goals.SetStatus(g, status, reason, now)
}
