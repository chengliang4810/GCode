package engine

import (
	"errors"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/model"
	goals "gcode/internal/session/goal"
)

type goalScope struct {
	sessionID string
	id        string
}

func (e *Engine) goalLocked(scope goalScope) *contracts.SessionGoal {
	index := e.state.SessionIndex(scope.sessionID)
	if index < 0 {
		return nil
	}
	goal := e.state.Sessions[index].Goal
	if goal == nil || goal.ID != scope.id {
		return nil
	}
	return goal
}

func (e *Engine) pauseArchivedGoalLocked(session *contracts.Session) goalScope {
	if !session.Goal.Running() {
		return goalScope{}
	}
	goals.SetStatus(session.Goal, contracts.GoalPaused, "Paused when the conversation was archived.", time.Now())
	return goalScope{session.ID, session.Goal.ID}
}

func (e *Engine) stopGoalWorkLocked(scope goalScope) {
	for _, run := range e.runs {
		if run.goal == scope {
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

func (e *Engine) goalCommandLocked(command contracts.UpdateGoal) error {
	index := e.state.SessionIndex(command.SessionID)
	if index < 0 {
		return errors.New("select a conversation before managing its goal")
	}
	session := &e.state.Sessions[index]
	run := e.runs[session.ID]
	var runningGoalID string
	if run != nil {
		runningGoalID = run.goal.id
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
		return err
	}
	if action == goals.Stop {
		e.stopGoalWorkLocked(goalScope{session.ID, command.ID})
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventGoalChanged, SessionID: session.ID})
	return nil
}

func (e *Engine) goalTextLocked(send contracts.SendMessage, checkout *gitworkspace.Checkout) (bool, error) {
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
		session, err := e.newSessionLocked(send.ProjectID, "", rootID)
		if err != nil {
			return true, err
		}
		index, send.SessionID = e.state.SessionIndex(session.ID), session.ID
		if checkout != nil {
			e.state.Sessions[index].CWD, e.state.Sessions[index].Branch, e.state.Sessions[index].WorktreeID = checkout.CWD, checkout.Branch, checkout.WorktreeID
			e.state.Sessions[index].SourceContext = checkout.Source
			checkout.Repo.Apply(&e.state, session.ProjectID)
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

func (e *Engine) continueGoalLocked(run *activeRun) []model.Message {
	g := e.goalLocked(run.goal)
	if g == nil {
		return nil
	}
	return run.continuation.Next(g, e.goalHasTasksLocked(run.goal), time.Now())
}

func (e *Engine) goalHasTasksLocked(scope goalScope) bool {
	for _, r := range e.runs {
		if r.subagent != nil && r.goal == scope {
			return true
		}
	}
	if owner := e.sessionTools[scope.sessionID]; owner != nil {
		for _, s := range owner.goals {
			if s == scope {
				return true
			}
		}
	}
	for _, row := range e.state.Queue {
		if row.SessionID == scope.sessionID && row.Steering() {
			return true
		}
	}
	return false
}

func (e *Engine) finishGoalTurnLocked(run *activeRun, err error) {
	g := e.goalLocked(run.goal)
	if !g.Running() {
		return
	}
	now := time.Now()
	if err == nil && e.goalHasTasksLocked(run.goal) {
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
