package engine

import (
	"context"
	"errors"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Engine) SendMessage(ctx context.Context, command contracts.SendMessage) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	if command.Send.SessionID == "" && command.Send.Checkout != nil {
		return e.checkoutSend(ctx, command)
	}
	return e.sendMessage(ctx, command, nil)
}

func (e *Engine) sendMessage(ctx context.Context, command contracts.SendMessage, checkout *checkoutResult) error {
	return e.mutate(ctx, mutationScope{sessionID: command.Send.SessionID, checkout: checkout}, func(tx *mutation) error {
		send := *command.Send
		if send.ProjectID == "" {
			send.ProjectID = command.ProjectID
		}
		return e.sendWithCheckoutLocked(send, checkout)
	})
}

func (e *Engine) StopMessage(ctx context.Context, command contracts.StopMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		if run := e.runs[command.SessionID]; run != nil {
			if goal := e.goalLocked(run.goal); run.goal.sessionID == command.SessionID && goal.Running() {
				return e.goalCommandLocked(contracts.UpdateGoal{
					Action: contracts.GoalPause, SessionID: command.SessionID, ID: goal.ID,
				})
			}
			// A stop is only visible while the run settles. Publish the request
			// on the run record first: the status names the phase and the finish
			// reason survives settlement, so a user stop stays distinguishable
			// from any other cancellation.
			// Context compaction owns its own record settlement and writes no
			// finish reason, so it keeps plain cancellation.
			stopped := false
			if !run.compacting {
				for i := range e.state.Runs {
					record := &e.state.Runs[i]
					if record.ID != run.id {
						continue
					}
					record.FinishReason = contracts.FinishReasonUserStop
					// Automation settlement copies the run status into its own
					// record. A transient phase would settle that record with a
					// status that never ends, so automation runs keep their own
					// status until they finish.
					if !e.automationOwnsRunLocked(*record) {
						record.Status = contracts.RunStatusStopping
						stopped = true
					}
				}
			}
			if stopped {
				// Subscribers must see the request before the run can settle;
				// the lock keeps settlement from interleaving with the mark.
				e.publishLocked(contracts.Event{Kind: contracts.EventRunStopping, SessionID: command.SessionID})
			}
			run.cancel()
		}
		return nil
	})
}

func (e *Engine) RetryMessage(ctx context.Context, command contracts.RetryMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		if e.runs[command.SessionID] != nil {
			return errors.New("session is already running")
		}
		index := e.sessionIndex(command.SessionID)
		if index < 0 {
			return errors.New("session not found")
		}
		if e.state.Sessions[index].ManagedExecution() {
			return errors.New("managed execution sessions are read-only")
		}
		if goal := e.state.Sessions[index].Goal; goal != nil && (goal.Running() || (goal.Status == contracts.GoalPaused || goal.Status == contracts.GoalUsageLimited) && (e.state.Sessions[index].LastOutcome == "interrupted" || e.state.Sessions[index].LastOutcome == "failed")) {
			return e.goalCommandLocked(contracts.UpdateGoal{Action: contracts.GoalResume, SessionID: command.SessionID, ID: goal.ID, RequestID: command.RequestID})
		}
		history := e.history[command.SessionID]
		if len(history) == 0 || (e.state.Sessions[index].SideChat && !slices.ContainsFunc(history, func(message model.Message) bool {
			return message.UserInput
		})) {
			return errors.New("no execution history to retry")
		}
		return e.resumeTurnLocked(e.state.Sessions[index], command.RequestID)
	})
}

func (e *Engine) AnswerQuestion(ctx context.Context, command contracts.AnswerQuestion) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		var answerChannel chan []contracts.QuestionAnswer
		var answerOwner *activeRun
		for _, run := range e.runs {
			if answer := run.answers[command.ID]; answer != nil {
				answerChannel = answer
				answerOwner = run
				break
			}
		}
		if answerChannel == nil || len(answerChannel) != 0 {
			return errors.New("question is no longer waiting for an answer")
		}
		foundQuestion := false
		for id, messages := range e.state.Messages {
			for i := range messages {
				for j := range messages[i].Blocks {
					question := messages[i].Blocks[j].Question
					if question != nil && question.ID == command.ID {
						if command.SessionID != "" && command.SessionID != id {
							return errors.New("question belongs to another session")
						}
						if question.Resolved {
							return errors.New("question is no longer waiting for an answer")
						}
						if err := contracts.ValidateQuestionAnswers(question.Pages, command.QuestionAnswers); err != nil {
							return err
						}
						question.Answers = contracts.CloneQuestionAnswers(command.QuestionAnswers)
						question.Resolved = true
						tx.required = []string{id}
						foundQuestion = true
					}
				}
			}
			e.state.Messages[id] = messages
		}
		if !foundQuestion {
			return errors.New("question request not found")
		}
		tx.afterCommit = func() {
			delete(answerOwner.answers, command.ID)
			answerChannel <- contracts.CloneQuestionAnswers(command.QuestionAnswers)
		}
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) RemoveQueuedMessage(ctx context.Context, command contracts.RemoveQueuedMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, queueID: command.ID}, func(tx *mutation) error {
		index := e.queuedIndexLocked(command.ID, command.SessionID)
		if index < 0 || e.state.Queue[index].Steering() {
			return errors.New("queued message not found")
		}

		e.state.Queue = slices.Delete(e.state.Queue, index, index+1)
		return tx.commit(contracts.Event{Kind: contracts.EventQueueChanged})
	})
}

func (e *Engine) SteerQueuedMessage(ctx context.Context, command contracts.SteerQueuedMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, queueID: command.ID}, func(tx *mutation) error {
		index := e.queuedIndexLocked(command.ID, command.SessionID)
		if index < 0 || e.state.Queue[index].Steering() {
			return errors.New("queued message not found")
		}

		if e.runs[e.state.Queue[index].SessionID] == nil {
			return e.handoffQueuedLocked(index)
		}
		e.state.Queue[index].Delivery = "steer"
		return tx.commit(contracts.Event{Kind: contracts.EventQueueChanged})
	})
}

func (e *Engine) EditQueuedMessage(ctx context.Context, command contracts.EditQueuedMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, queueID: command.ID}, func(tx *mutation) error {
		index := e.queuedIndexLocked(command.ID, command.SessionID)
		if index < 0 || e.state.Queue[index].Steering() {
			return errors.New("queued message not found")
		}

		if err := e.editQueuedLocked(index, command.Text); err != nil {
			return err
		}
		return tx.commit(contracts.Event{Kind: contracts.EventQueueChanged})
	})
}

func (e *Engine) MoveQueuedMessage(ctx context.Context, command contracts.MoveQueuedMessage) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, queueID: command.Reorder.SourceID}, func(tx *mutation) error {
		return e.moveQueuedLocked(*command.Reorder, command.SessionID)
	})
}

func (e *Engine) StopTask(ctx context.Context, command contracts.StopTask) error {
	if err := command.Validate(); err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if owner := e.sessionTools[command.SessionID]; owner != nil {
		return owner.tasks.Stop(command.ID)
	}
	return errors.New("background task not found")

}

func (e *Engine) ReleaseAttachment(ctx context.Context, command contracts.ReleaseAttachment) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.releaseAttachment(ctx, command.ID)
}

func (e *Engine) UpdateGoal(ctx context.Context, command contracts.UpdateGoal) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		err := e.goalCommandLocked(command)
		if index := e.sessionIndex(command.SessionID); index >= 0 {
			e.sessionLogf(e.state.Sessions[index], "goal.action kind=%d goal=%q request=%q failed=%t", command.Action, command.ID, command.RequestID, err != nil)
		}
		return err
	})
}

// automationOwnsRunLocked reports whether a live automation attempt owns the
// run record. Automation settlement copies the run status into its own record,
// so it must not observe a transient phase that never ends.
func (e *Engine) automationOwnsRunLocked(record contracts.Run) bool {
	if record.RequestID == "" {
		return false
	}
	for _, attempt := range e.state.AutomationRuns {
		if attempt.ID == record.RequestID && attempt.Status == "running" {
			return true
		}
	}
	return false
}
