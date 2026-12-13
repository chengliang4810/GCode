package engine

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Engine) drainPendingLocked(sessionID string, idle bool) []model.Message {
	messages := []model.Message{}
	remaining := make([]contracts.QueuedMessage, 0, len(e.state.Queue))
	for _, queued := range e.state.Queue {
		internal := queued.Source == "subagent" || queued.Source == "hook"
		// Human inputs each open a new task. They are handed off at a safe
		// boundary instead of being folded into this task's statistics.
		if !internal {
			remaining = append(remaining, queued)
			continue
		}
		if queued.SessionID != sessionID || (!idle && queued.Delivery != "steer") {
			remaining = append(remaining, queued)
			continue
		}
		if idle && len(messages) > 0 {
			remaining = append(remaining, queued)
			continue
		}
		input := queued.Text
		message, err := e.inputMessageLocked(input, queued.Attachments)
		if err != nil {
			message = model.Message{Role: "user", Text: input + "\nAttachment error: " + err.Error()}
		}
		message.UserInput = false
		message.InputIDs = nil
		messages = append(messages, message)
	}
	e.state.Queue = remaining
	if len(messages) > 0 {
		e.publishLocked(contracts.Event{Kind: "queue.changed", SessionID: sessionID})
	}
	return messages
}

// A steer takes the next model-step boundary, after the current tool batch.
// Ordinary inputs wait for idle. Neither path cancels an accepted request.
func (e *Engine) handoffUserInputLocked(sessionID string, run *activeRun, idle bool) bool {
	if run.nextInput != nil {
		return true
	}
	if !idle && run.messageID == "" {
		// Every accepted user task gets its first request before a later
		// steer can hand off again.
		return false
	}
	for _, queued := range e.state.Queue {
		if queued.SessionID != sessionID || queued.Source == "subagent" || queued.Source == "hook" || queued.Source == contracts.WorkflowResultSource ||
			(!idle && queued.Delivery != "steer") {
			continue
		}
		run.nextInput = &queued
		return true
	}
	return false
}

func (e *Engine) queuedIndexLocked(id, sessionID string) int {
	return slices.IndexFunc(e.state.Queue, func(queued contracts.QueuedMessage) bool {
		return queued.ID == id && (sessionID == "" || queued.SessionID == sessionID)
	})
}

// Send now gives the selected row priority. It stays durable until the next
// run commits, including while cancellation of the previous run is in flight.
func (e *Engine) sendQueuedNowLocked(index int) error {
	queued := e.state.Queue[index]
	if run := e.runs[queued.SessionID]; run != nil && !e.closed {
		if run.nextInput != nil {
			// A handoff already owns the next boundary; retain this accepted
			// input in the queue without asking the user to wait or stop.
			return nil
		}
		copy(e.state.Queue[1:index+1], e.state.Queue[:index])
		e.state.Queue[0] = queued
		if err := e.persistLocked(queued.SessionID); err != nil {
			return err
		}
		run.nextInput = &queued
		run.inputInterrupt = true
		e.publishLocked(contracts.Event{Kind: "queue.changed", SessionID: queued.SessionID})
		run.cancel()
		return nil
	}
	return e.handoffQueuedLocked(index, nil)
}

func (e *Engine) handoffWorkflowResultLocked(sessionID string) error {
	for i, queued := range e.state.Queue {
		if queued.SessionID == sessionID && queued.Source == contracts.WorkflowResultSource {
			return e.handoffQueuedLocked(i, nil)
		}
	}
	return nil
}

func (e *Engine) handoffNextQueuedLocked(sessionID string, humanOnly bool) (bool, error) {
	for i, queued := range e.state.Queue {
		internal := queued.Source == "subagent" || queued.Source == "hook" || queued.Source == contracts.WorkflowResultSource
		if queued.SessionID == sessionID && (!humanOnly || !internal) {
			return true, e.handoffQueuedLocked(i, nil)
		}
	}
	return false, nil
}

// The next run and removal of its input commit together. A failed admission
// restores the row at its original position, including its priority.
func (e *Engine) handoffQueuedLocked(index int, carry []contracts.ReplyFileChange) error {
	queued := e.state.Queue[index]
	sessionID := queued.SessionID
	internal := queued.Source == "subagent" || queued.Source == "hook" || queued.Source == contracts.WorkflowResultSource
	if internal {
		if err := e.ensureSessionDataLocked(sessionID); err != nil {
			return err
		}
	}
	if e.runs[sessionID] == nil && e.hasRecoverableTeamTurnLocked(sessionID) {
		return errors.New("continue the interrupted team turn before delivering another input")
	}
	before := contracts.CloneSnapshot(e.state)
	history, executionContext := model.CloneMessages(e.history[sessionID]), model.CloneMessages(e.context[sessionID])
	dirty, checkpoints := maps.Clone(e.sessionDirty), maps.Clone(e.teamCheckpoints)
	goalCheckpoints := maps.Clone(e.goalCheckpoints)
	e.state.Queue = slices.Delete(e.state.Queue, index, index+1)
	var err error
	if internal {
		e.history[sessionID] = append(e.history[sessionID], model.Message{Role: "user", Text: queued.Text})
		e.context[sessionID] = append(e.context[sessionID], model.Message{Role: "user", Text: queued.Text})
		index := e.sessionIndex(sessionID)
		if index < 0 {
			err = errors.New("session not found")
		} else {
			err = e.startAutomaticLocked(e.state.Sessions[index], queued.RequestID)
		}
	} else {
		err = e.startQueuedUserLocked(sessionID, queued, carry)
	}
	if err != nil {
		e.state = before
		e.history[sessionID], e.context[sessionID] = history, executionContext
		e.sessionDirty, e.teamCheckpoints = dirty, checkpoints
		e.goalCheckpoints = goalCheckpoints
		if queued.Source == "subagent" {
			e.failSubagentContinuationLocked(sessionID, err)
		} else {
			_ = e.persistLocked(sessionID)
		}
		return err
	}
	e.publishLocked(contracts.Event{Kind: "queue.changed", SessionID: sessionID})
	return nil
}

func (e *Engine) startQueuedUserLocked(sessionID string, queued contracts.QueuedMessage, carry []contracts.ReplyFileChange) error {
	index := e.sessionIndex(sessionID)
	if index < 0 {
		return errors.New("session not found")
	}
	session := e.state.Sessions[index]
	var selected, reasoning *string
	if queued.ModelID != "" {
		selected = &queued.ModelID
	}
	if queued.ReasoningLevel != "" {
		reasoning = &queued.ReasoningLevel
	}
	if err := e.setSessionModelLocked(&session, selected, reasoning); err != nil {
		return err
	}
	prompt := queued.Prompt
	if prompt == "" {
		var err error
		prompt, err = e.expandPromptLocked(session.CWD, queued.Text)
		if err != nil {
			return err
		}
	}
	message, err := e.inputMessageLocked(prompt, queued.Attachments)
	if err != nil {
		return err
	}
	message.SourceText, message.InputIDs = queued.Text, []string{queued.ID}
	e.acceptGoalInputLocked(sessionID, session.Goal)
	e.appendTaskInputLocked(session, message)
	e.appendUserLocked(sessionID, queued.Text)
	messages := e.state.Messages[sessionID]
	messages[len(messages)-1].ID = queued.ID
	messages[len(messages)-1].RequestID = queued.RequestID
	messages[len(messages)-1].FileChanges = carry
	for _, item := range queued.Attachments {
		attachment := item
		messages[len(messages)-1].Blocks = append(messages[len(messages)-1].Blocks, contracts.Block{ID: id("block"), Kind: "attachment", Attachment: &attachment})
	}
	teamReference, err := teamReferenceInPrompt(queued.Text)
	if err != nil {
		return err
	}
	if teamReference != nil {
		if err := e.createReferencedTeamLocked(session, *teamReference, queued.ID, teamTaskText(queued.Text)); err != nil {
			return err
		}
	}
	if err := e.startLocked(session, queued.ID); err != nil {
		return err
	}
	if run := e.runs[sessionID]; run != nil && run.goal.id != "" {
		run.pending[queued.ID] = queued
	}
	return nil
}

// moveQueuedLocked reorders a queued row ahead of or behind another row of
// the same session.
func (e *Engine) moveQueuedLocked(in contracts.ReorderInput, sessionID string) error {
	from := e.queuedIndexLocked(in.SourceID, sessionID)
	to := e.queuedIndexLocked(in.TargetID, sessionID)
	if from < 0 || to < 0 {
		return errors.New("queued message not found")
	}
	if from == to {
		return nil
	}
	queued := e.state.Queue[from]
	if e.state.Queue[to].SessionID != queued.SessionID {
		return errors.New("queued messages belong to different sessions")
	}
	e.state.Queue = slices.Delete(e.state.Queue, from, from+1)
	if from < to {
		to--
	}
	if in.After {
		to++
	}
	to = min(max(to, 0), len(e.state.Queue))
	e.state.Queue = slices.Insert(e.state.Queue, to, queued)
	if err := e.persistLocked(queued.SessionID); err != nil {
		return err
	}
	e.publishLocked(contracts.Event{Kind: "queue.changed", SessionID: queued.SessionID})
	return nil
}

func (e *Engine) wakeRunLocked(sessionID string) {
	if run := e.runs[sessionID]; run != nil && run.wake != nil {
		select {
		case run.wake <- struct{}{}:
		default:
		}
	}
}

func (e *Engine) restoreGoalInputsLocked(sessionID string, run *activeRun) {
	if len(run.pending) == 0 {
		return
	}
	// Retry only the undelivered input. The remaining queue may have been
	// manually reordered, including rows owned by unrelated conversations.
	restored := make([]contracts.QueuedMessage, 0, len(run.pending))
	for _, item := range run.pending {
		restored = append(restored, item)
	}
	slices.SortFunc(restored, func(a, b contracts.QueuedMessage) int {
		if order := a.CreatedAt.Compare(b.CreatedAt); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	at := 0
	if run.inputInterrupt && run.nextInput != nil {
		// Send now already owns the first slot, even across a restart.
		at = e.queuedIndexLocked(run.nextInput.ID, sessionID) + 1
	}
	e.state.Queue = slices.Insert(e.state.Queue, at, restored...)
	e.history[sessionID] = slices.DeleteFunc(e.history[sessionID], func(message model.Message) bool {
		return slices.ContainsFunc(message.InputIDs, func(id string) bool { _, found := run.pending[id]; return found })
	})
	// A compacted summary can contain both earlier work and an input that
	// never reached the executor. Rebuild from the complete saved history
	// instead of deleting that summary and losing the earlier work.
	e.context[sessionID] = model.CloneMessages(e.history[sessionID])
	delete(e.contextMemories, sessionID)
	e.state.Messages[sessionID] = slices.DeleteFunc(e.state.Messages[sessionID], func(message contracts.Message) bool {
		_, found := run.pending[message.ID]
		return found
	})
	clear(run.pending)
}
