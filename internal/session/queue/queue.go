package queue

import (
	"errors"
	"slices"
	"time"

	"gcode/internal/contracts"
)

func Find(rows []contracts.QueuedMessage, sessionID, id string) int {
	return slices.IndexFunc(rows, func(row contracts.QueuedMessage) bool {
		return row.ID == id && (sessionID == "" || row.SessionID == sessionID)
	})
}

// Next selects only automatic work. User steering belongs to the open
// execution and can never start another one.
func Next(state *contracts.Snapshot, sessionID string) int {
	i := state.SessionIndex(sessionID)
	if i < 0 {
		return -1
	}
	first := -1
	for index, row := range state.Queue {
		if row.SessionID != sessionID {
			continue
		}
		if row.Internal() {
			return index
		}
		if first < 0 && !row.Steering() && state.Sessions[i].QueuePauseID == "" {
			first = index
		}
	}
	return first
}

// Settle returns undelivered user steering to the queue. A later successful
// run must not release a queue paused by an earlier interruption.
func Settle(state *contracts.Snapshot, sessionID string, failed bool) bool {
	i := state.SessionIndex(sessionID)
	if i < 0 {
		return false
	}
	session := &state.Sessions[i]
	changed, pending := false, false
	for index, row := range state.Queue {
		if row.SessionID != sessionID || row.Internal() {
			continue
		}
		pending = true
		if row.Steering() {
			state.Queue[index].Delivery = contracts.DeliveryFollowUp
			changed = true
		}
	}
	if !pending && session.QueuePauseID != "" {
		session.QueuePauseID = ""
		return true
	}
	if pending && (failed || changed) && session.QueuePauseID == "" {
		session.QueuePauseID = contracts.NewID("pause")
		return true
	}
	return changed
}

// Remove clears the pause together with the last user input. Its rollback
// covers handoffs that fail before the new execution is durable.
func Remove(state *contracts.Snapshot, index int) func() {
	rows := state.Queue
	row := rows[index]
	state.Queue = slices.Delete(slices.Clone(rows), index, index+1)
	i := state.SessionIndex(row.SessionID)
	var pauseID string
	if i >= 0 && !row.Internal() && state.Sessions[i].QueuePauseID != "" && size(state.Queue, row.SessionID) == 0 {
		pauseID = state.Sessions[i].QueuePauseID
		state.Sessions[i].QueuePauseID = ""
	}
	return func() {
		state.Queue = rows
		if pauseID != "" {
			state.Sessions[i].QueuePauseID = pauseID
		}
	}
}

func Resume(state *contracts.Snapshot, command contracts.ResumeQueue) (int, error) {
	i := state.SessionIndex(command.SessionID)
	if i < 0 || command.PauseID == "" || state.Sessions[i].QueuePauseID != command.PauseID {
		return -1, contracts.ErrQueueChanged
	}
	for index, row := range state.Queue {
		if row.SessionID == command.SessionID && !row.Steering() {
			state.Sessions[i].QueuePauseID = ""
			return index, nil
		}
	}
	return -1, contracts.ErrQueueChanged
}

func Append(rows []contracts.QueuedMessage, session contracts.Session, send contracts.SendMessage, prompt string) ([]contracts.QueuedMessage, error) {
	if size(rows, session.ID) >= 100 {
		return rows, errors.New("session message queue is full")
	}
	if send.Delivery == "" {
		send.Delivery = contracts.DeliveryFollowUp
	}
	return append(rows, contracts.QueuedMessage{
		ID: contracts.NewID("queue"), SessionID: session.ID, RequestID: send.RequestID, CreatedAt: time.Now(),
		Text: send.Text, Prompt: prompt, Delivery: send.Delivery,
		Attachments: send.Attachments, Annotations: send.Annotations,
		ModelID: session.ModelID, ReasoningLevel: session.ReasoningLevel,
	}), nil
}

func size(rows []contracts.QueuedMessage, sessionID string) int {
	count := 0
	for _, row := range rows {
		if row.SessionID == sessionID && !row.Internal() {
			count++
		}
	}
	return count
}

func Move(rows []contracts.QueuedMessage, sessionID string, order contracts.ReorderInput) error {
	from, to := Find(rows, sessionID, order.SourceID), Find(rows, sessionID, order.TargetID)
	if from < 0 || to < 0 || rows[from].SessionID != rows[to].SessionID {
		return errors.New("queued messages must belong to the same conversation")
	}
	if rows[from].Steering() || rows[to].Steering() {
		return errors.New("only follow-up messages can be moved")
	}
	if from == to {
		return nil
	}
	item := rows[from]
	if from < to {
		to--
	}
	if order.After {
		to++
	}
	if from < to {
		copy(rows[from:to], rows[from+1:to+1])
	}
	if from > to {
		copy(rows[to+1:from+1], rows[to:from])
	}
	rows[to] = item
	return nil
}

// Coordinator instructions belong to the child execution that accepted them.
func DiscardCoordinatorMessages(rows []contracts.QueuedMessage, sessionID string) []contracts.QueuedMessage {
	return slices.DeleteFunc(rows, func(row contracts.QueuedMessage) bool {
		return row.SessionID == sessionID && row.Source == contracts.QueueCoordinator
	})
}
