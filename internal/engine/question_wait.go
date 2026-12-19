package engine

import (
	"context"
	"gcode/internal/contracts"
)

func (e *Engine) questionWait(ctx context.Context, sessionID string, run *activeRun, answer chan []contracts.QuestionAnswer, questionID string) ([]contracts.QuestionAnswer, error) {
	defer func() {
		e.mu.Lock()
		delete(run.answers, questionID)
		if index := e.sessionIndex(sessionID); index >= 0 {
			e.state.Sessions[index].Status = contracts.Working
		}
		e.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case value := <-answer:
		return value, nil
	}
}
