package host

import (
	"context"
	"time"

	"gcode/internal/contracts"
	sessions "gcode/internal/session"
)

func (e *Host) askQuestion(ctx context.Context, sessionID string, run *sessions.Execution, pages []contracts.QuestionPage) ([]contracts.QuestionAnswer, error) {
	e.mu.Lock()
	var pending *sessions.Question
	err := e.retryRunSaveLocked(sessionID, run, func() error {
		var err error
		pending, err = e.saveQuestionLocked(ctx, sessionID, run, pages)
		return err
	})
	if err != nil {
		e.mu.Unlock()
		return nil, err
	}
	run.Question = pending
	e.publishLocked(contracts.Event{Kind: contracts.EventInputRequested, SessionID: sessionID})
	e.mu.Unlock()
	answers, err := pending.Wait(ctx)
	if err != nil {
		e.mu.Lock()
		if run.Question == pending {
			run.Question = nil
		}
		e.mu.Unlock()
	}
	return answers, err
}

func (e *Host) saveQuestionLocked(ctx context.Context, sessionID string, run *sessions.Execution, pages []contracts.QuestionPage) (*sessions.Question, error) {
	if ctx.Err() != nil || e.closed || e.runs[sessionID] != run {
		return nil, context.Canceled
	}
	messages := e.state.Messages[sessionID]
	count := len(messages)
	index := run.Reply.Index
	if index >= len(messages) || messages[index].ID != run.Reply.ID {
		index = len(messages)
		messages = append(messages, contracts.Message{ID: contracts.NewID("message"), SessionID: sessionID, TurnID: run.ID, Role: "assistant", CreatedAt: time.Now()})
	}
	if run.Question != nil {
		return nil, contracts.ErrQuestionClosed
	}
	at := e.state.SessionIndex(sessionID)
	if at < 0 {
		return nil, context.Canceled
	}
	pending := sessions.Ask(&messages[index], index, contracts.NewID("question"), pages)
	e.state.Messages[sessionID] = messages
	e.state.Sessions[at].Status = contracts.AwaitingInput
	if err := e.persistLocked(sessionID); err != nil {
		e.state.Sessions[at].Status = contracts.Working
		e.state.Messages[sessionID] = messages[:count]
		messages[index].Blocks = messages[index].Blocks[:len(messages[index].Blocks)-1]
		return nil, err
	}
	return pending, nil
}

func (e *Host) AnswerQuestion(ctx context.Context, command contracts.AnswerQuestion) error {
	if err := command.Validate(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	sessionID := command.SessionID
	run := e.runs[sessionID]
	at := e.state.SessionIndex(sessionID)
	if !run.WaitingForQuestion(command.ID) || at < 0 || e.state.Sessions[at].Status != contracts.AwaitingInput {
		return contracts.ErrQuestionClosed
	}
	answers := contracts.CloneQuestionAnswers(command.QuestionAnswers)
	err := run.Question.Resolve(e.state.Messages[sessionID], command.ID, answers, func() error {
		e.state.Sessions[at].Status = contracts.Working
		if err := e.persistLocked(sessionID); err != nil {
			e.state.Sessions[at].Status = contracts.AwaitingInput
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	run.Question = nil
	e.publishLocked(contracts.Event{Kind: contracts.EventInputAnswered, SessionID: sessionID})
	return nil
}
