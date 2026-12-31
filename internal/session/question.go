package session

import (
	"context"

	"gcode/internal/contracts"
)

type Question struct {
	id             string
	message, block int
	reply          chan []contracts.QuestionAnswer
}

func Ask(message *contracts.Message, index int, id string, pages []contracts.QuestionPage) *Question {
	pending := &Question{id: id, message: index, block: len(message.Blocks), reply: make(chan []contracts.QuestionAnswer, 1)}
	message.Blocks = append(message.Blocks, contracts.Block{
		ID: id, Kind: "question", Question: &contracts.Question{ID: id, Pages: pages},
	})
	return pending
}

func (q *Question) ID() string { return q.id }

func (x *Execution) WaitingForQuestion(id string) bool {
	return x != nil && x.Question != nil && x.Question.id == id && x.CheckTarget(x.ID) == nil
}

func (q *Question) Wait(ctx context.Context) ([]contracts.QuestionAnswer, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case answer := <-q.reply:
		return answer, nil
	}
}

func (q *Question) Resolve(messages []contracts.Message, id string, answers []contracts.QuestionAnswer, save func() error) error {
	if q == nil || q.id != id || q.message >= len(messages) || q.block >= len(messages[q.message].Blocks) {
		return contracts.ErrQuestionClosed
	}
	target := messages[q.message].Blocks[q.block].Question
	if target == nil || target.ID != id || target.Resolved {
		return contracts.ErrQuestionClosed
	}
	if err := contracts.ValidateQuestionAnswers(target.Pages, answers); err != nil {
		return err
	}
	before := *target
	target.Answers = contracts.CloneQuestionAnswers(answers)
	target.Resolved = true
	if err := save(); err != nil {
		*target = before
		return err
	}
	q.reply <- answers
	return nil
}
