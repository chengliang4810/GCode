package engine

import (
	"context"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/session"
)

func (e *Engine) askQuestion(ctx context.Context, sessionID string, run *activeRun, pages []contracts.QuestionPage) ([]contracts.QuestionAnswer, error) {
	e.mu.Lock()
	if ctx.Err() != nil || e.closed || e.runs[sessionID] != run {
		e.mu.Unlock()
		return nil, context.Canceled
	}
	messages := e.state.Messages[sessionID]
	count := len(messages)
	index := run.reply.Index
	if index >= len(messages) || messages[index].ID != run.reply.ID {
		index = len(messages)
		messages = append(messages, contracts.Message{ID: contracts.NewID("message"), SessionID: sessionID, TurnID: run.id, Role: "assistant", CreatedAt: time.Now()})
	}
	if run.question != nil {
		e.mu.Unlock()
		return nil, contracts.ErrQuestionClosed
	}
	at := e.state.SessionIndex(sessionID)
	if at < 0 {
		e.mu.Unlock()
		return nil, context.Canceled
	}
	pending := session.Ask(&messages[index], index, contracts.NewID("question"), pages)
	e.state.Messages[sessionID] = messages
	e.state.Sessions[at].Status = contracts.AwaitingInput
	if err := e.persistLocked(sessionID); err != nil {
		e.state.Sessions[at].Status = contracts.Working
		e.state.Messages[sessionID] = messages[:count]
		messages[index].Blocks = messages[index].Blocks[:len(messages[index].Blocks)-1]
		e.mu.Unlock()
		return nil, err
	}
	run.question = pending
	e.publishLocked(contracts.Event{Kind: contracts.EventInputRequested, SessionID: sessionID})
	e.mu.Unlock()
	answers, err := pending.Wait(ctx)
	if err != nil {
		e.mu.Lock()
		if run.question == pending {
			run.question = nil
		}
		e.mu.Unlock()
	}
	return answers, err
}

func (e *Engine) AnswerQuestion(ctx context.Context, command contracts.AnswerQuestion) error {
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
	if run == nil || run.question == nil || at < 0 || e.state.Sessions[at].Status != contracts.AwaitingInput {
		return contracts.ErrQuestionClosed
	}
	answers := contracts.CloneQuestionAnswers(command.QuestionAnswers)
	err := run.question.Resolve(e.state.Messages[sessionID], command.ID, answers, func() error {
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
	run.question = nil
	e.publishLocked(contracts.Event{Kind: contracts.EventInputAnswered, SessionID: sessionID})
	return nil
}
