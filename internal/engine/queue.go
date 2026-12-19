package engine

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/queue"
)

func (e *Engine) queuedIndexLocked(id, sessionID string) int {
	return queue.Find(e.state.Queue, sessionID, id)
}

func (e *Engine) pendingInputsLocked(sessionID string) ([]model.Message, error) {
	var inputs []model.Message
	for _, row := range e.state.Queue {
		if row.SessionID != sessionID || !row.Steering() {
			continue
		}
		message, err := e.queuedInputLocked(row)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, message)
	}
	return inputs, nil
}

func (e *Engine) queuedInputLocked(row contracts.QueuedMessage) (model.Message, error) {
	if row.Internal() {
		return model.Message{Role: "user", Text: row.Text, InputIDs: []string{row.ID}}, nil
	}
	text := row.Prompt
	if text == "" {
		text = row.Text
	}
	message, err := e.inputMessageLocked(text, row.Attachments)
	if err != nil {
		return model.Message{}, err
	}
	message.SourceText, message.InputIDs = row.Text, []string{row.ID}
	return message, nil
}

func (e *Engine) displayQueuedInputLocked(row contracts.QueuedMessage, runID string) *contracts.Message {
	e.appendUserLocked(row.SessionID, row.Text)
	messages := e.state.Messages[row.SessionID]
	user := &messages[len(messages)-1]
	user.ID, user.RequestID, user.TurnID = row.ID, row.RequestID, runID
	for _, item := range row.Attachments {
		user.Blocks = append(user.Blocks, contracts.Block{ID: contracts.NewID("block"), Kind: "attachment", Attachment: &item})
	}
	for _, item := range row.Annotations {
		annotation := item.Bounded()
		user.Blocks = append(user.Blocks, contracts.Block{ID: contracts.NewID("block"), Kind: "annotation", Annotation: &annotation})
	}
	return user
}

func (e *Engine) commitSteeringLocked(sessionID string, run *activeRun, message model.Message) error {
	i := queue.Find(e.state.Queue, sessionID, message.InputIDs[0])
	if i < 0 || !e.state.Queue[i].Steering() {
		return errors.New("steering input is no longer pending")
	}
	row := e.state.Queue[i]
	rows, messages := e.state.Queue, e.state.Messages[sessionID]
	e.state.Queue = slices.Delete(slices.Clone(rows), i, i+1)
	var user *contracts.Message
	if !row.Internal() {
		user = e.displayQueuedInputLocked(row, run.id)
	}
	if err := e.persistLocked(sessionID); err != nil {
		e.state.Queue, e.state.Messages[sessionID] = rows, messages
		return err
	}
	if user != nil {
		run.sideChat = e.journal.Transcripts[sessionID].SideChatBoundary()
		e.publishLocked(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: sessionID, RunID: run.id, RequestID: row.RequestID, Message: user})
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: sessionID, RunID: run.id, RequestID: row.RequestID})
	return nil
}

func (e *Engine) handoffNextQueuedLocked(sessionID string) (bool, error) {
	index := queue.Next(e.state.Queue, sessionID)
	if index < 0 {
		return false, nil
	}
	return true, e.handoffQueuedLocked(index)
}

func (e *Engine) handoffQueuedLocked(index int) error {
	queued := e.state.Queue[index]
	sessionID := queued.SessionID
	if err := e.journal.EnsureLoaded(sessionID); err != nil {
		return err
	}
	si := e.state.SessionIndex(sessionID)
	if si < 0 {
		return errors.New("session not found")
	}
	session := e.state.Sessions[si]
	if session.Archived || session.ManagedExecution() {
		return errors.New("conversation is not available for new input")
	}
	if !queued.Internal() {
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
	}
	message, err := e.queuedInputLocked(queued)
	if err != nil {
		return err
	}
	rows, messages := e.state.Queue, e.state.Messages[sessionID]
	history, executionContext := e.journal.Transcripts[sessionID].History, e.journal.Transcripts[sessionID].Context
	dirty := maps.Clone(e.journal.Dirty)
	e.state.Queue = slices.Delete(slices.Clone(rows), index, index+1)
	e.appendTaskInputLocked(session, message)
	if queued.Internal() {
		err = e.startAutomaticLocked(session, queued.RequestID)
	} else {
		e.displayQueuedInputLocked(queued, "")
		err = e.startLocked(session, queued.RequestID)
	}
	if err != nil {
		e.state.Queue, e.state.Messages[sessionID] = rows, messages
		e.journal.Transcripts[sessionID].History, e.journal.Transcripts[sessionID].Context = history, executionContext
		e.journal.Dirty = dirty
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: sessionID})
	return nil
}

func (e *Engine) editQueuedLocked(i int, text string) error {
	row := e.state.Queue[i]
	if strings.TrimSpace(text) == "" && len(row.Attachments) == 0 && len(row.Annotations) == 0 {
		return errors.New("message is empty")
	}
	session := e.state.SessionIndex(row.SessionID)
	if session < 0 {
		return errors.New("session not found")
	}
	for _, annotation := range row.Annotations {
		ref := annotation.Link()
		if !strings.Contains(text, ref) {
			text += "\n\n" + ref
		}
	}
	prompt, err := e.expandPromptLocked(e.state.Sessions[session].CWD, text)
	if err != nil {
		return err
	}
	e.state.Queue[i].Text, e.state.Queue[i].Prompt = text, prompt
	return nil
}

func (e *Engine) moveQueuedLocked(in contracts.ReorderInput, sessionID string) error {
	if err := queue.Move(e.state.Queue, sessionID, in); err != nil {
		return err
	}
	if sessionID == "" {
		sessionID = e.state.Queue[queue.Find(e.state.Queue, "", in.SourceID)].SessionID
	}
	if err := e.persistLocked(sessionID); err != nil {
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: sessionID})
	return nil
}
