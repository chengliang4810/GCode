package host

import (
	"context"
	"errors"
	"gcode/internal/gitworkspace"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/queue"
)

func (e *Host) SendMessage(ctx context.Context, command contracts.SendMessage) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	if command.SessionID == "" && command.Checkout != nil {
		return e.checkoutSend(ctx, command)
	}
	return e.sendMessage(ctx, command, nil, nil)
}

func (e *Host) sendMessage(ctx context.Context, command contracts.SendMessage, checkout *gitworkspace.Checkout, prepared *preparedInput) error {
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, checkout: checkout}, func(tx *mutation) error {
		if err := e.sendWithCheckoutLocked(command, checkout, prepared); err != nil {
			return err
		}
		if checkout != nil && checkout.Accepted && checkout.Repo != nil {
			e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged, ResourceID: checkout.ProjectID})
		}
		return nil
	})
}

func (e *Host) StopMessage(ctx context.Context, command contracts.StopMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		run := e.runs[command.SessionID]
		if err := run.CheckTarget(command.RunID); err != nil {
			return err
		}
		if command.QuestionID != "" && !run.WaitingForQuestion(command.QuestionID) {
			return contracts.ErrQuestionClosed
		}
		if goal := e.goalLocked(run.Goal); run.Goal.SessionID == command.SessionID && goal.Running() {
			return e.goalCommandLocked(contracts.UpdateGoal{
				Action: contracts.GoalPause, SessionID: command.SessionID, ID: goal.ID,
			})
		}
		for i := len(e.state.Runs) - 1; i >= 0; i-- {
			record := &e.state.Runs[i]
			if record.ID != run.ID {
				continue
			}
			record.FinishReason = contracts.FinishReasonUserStop
			record.Status = contracts.RunStatusStopping
			e.publishLocked(contracts.Event{Kind: contracts.EventRunStopping, SessionID: command.SessionID, RunID: run.ID})
			break
		}
		run.Stop()
		return nil
	})
}

func (e *Host) RetryMessage(ctx context.Context, command contracts.RetryMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		if e.library.Submitted(command.RequestID) {
			return nil
		}
		session, err := e.library.RetryTarget(command)
		if err != nil {
			return err
		}
		if goal := session.Goal; goal != nil && (goal.Running() || (goal.Status == contracts.GoalPaused || goal.Status == contracts.GoalUsageLimited) && (session.LastOutcome == contracts.RunStatusInterrupted || session.LastOutcome == contracts.RunStatusFailed)) {
			return e.goalCommandLocked(contracts.UpdateGoal{Action: contracts.GoalResume, SessionID: command.SessionID, ID: goal.ID, RequestID: command.RequestID})
		}
		history := e.journal.Transcripts[command.SessionID].History
		if len(history) == 0 || (session.SideChat && !slices.ContainsFunc(history, func(message model.Message) bool {
			return message.UserInput
		})) {
			return errors.New("no execution history to retry")
		}
		return e.resumeTurnLocked(session, command.RequestID)
	})
}

func (e *Host) RemoveQueuedMessage(ctx context.Context, command contracts.RemoveQueuedMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, queueID: command.ID}, func(tx *mutation) error {
		index := e.queuedIndexLocked(command.ID, command.SessionID)
		if index < 0 || e.state.Queue[index].Steering() {
			return errors.New("queued message not found")
		}

		id := e.state.Queue[index].SessionID
		queue.Remove(&e.state, index)
		return tx.commit(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: id})
	})
}

func (e *Host) SteerQueuedMessage(ctx context.Context, command contracts.SteerQueuedMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, queueID: command.ID}, func(tx *mutation) error {
		index := e.queuedIndexLocked(command.ID, command.SessionID)
		if index < 0 || e.state.Queue[index].Steering() {
			return errors.New("queued message not found")
		}

		run := e.runs[command.SessionID]
		if err := run.CheckSteering(command.RunID); err != nil {
			return err
		}
		e.state.Queue[index].Delivery = contracts.DeliverySteer
		return tx.commit(contracts.Event{Kind: contracts.EventQueueChanged})
	})
}

func (e *Host) RunQueuedMessage(ctx context.Context, command contracts.RunQueuedMessage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		if e.runs[command.SessionID] != nil {
			return contracts.ErrRunChanged
		}
		i := e.queuedIndexLocked(command.ID, command.SessionID)
		if i < 0 || e.state.Queue[i].Steering() {
			return errors.New("queued message not found")
		}
		return e.handoffQueuedLocked(i)
	})
}

func (e *Host) ResumeQueue(ctx context.Context, command contracts.ResumeQueue) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		if e.runs[command.SessionID] != nil {
			return contracts.ErrRunChanged
		}
		i, err := queue.Resume(&e.state, command)
		if err != nil {
			return err
		}
		return e.handoffQueuedLocked(i)
	})
}

func (e *Host) EditQueuedMessage(ctx context.Context, command contracts.EditQueuedMessage) error {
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

func (e *Host) MoveQueuedMessage(ctx context.Context, command contracts.MoveQueuedMessage) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, queueID: command.Reorder.SourceID}, func(tx *mutation) error {
		return e.moveQueuedLocked(*command.Reorder, command.SessionID)
	})
}

func (e *Host) StopTask(ctx context.Context, command contracts.StopTask) error {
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

func (e *Host) ReleaseAttachment(ctx context.Context, command contracts.ReleaseAttachment) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.releaseAttachment(ctx, command.ID)
}

func (e *Host) UpdateGoal(ctx context.Context, command contracts.UpdateGoal) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		err := e.goalCommandLocked(command)
		if index := e.state.SessionIndex(command.SessionID); index >= 0 {
			e.journal.Logf(e.state.Sessions[index], "goal.action kind=%d goal=%q request=%q failed=%t", command.Action, command.ID, command.RequestID, err != nil)
		}
		return err
	})
}

// automationOwnsRunLocked reports whether a live automation attempt owns the
// run record. Automation settlement copies the run status into its own record,
// so it must not observe a transient phase that never ends.
