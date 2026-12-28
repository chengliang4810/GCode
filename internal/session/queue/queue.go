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

func Next(rows []contracts.QueuedMessage, sessionID string) int {
	first := -1
	for i, row := range rows {
		if row.SessionID != sessionID {
			continue
		}
		if row.Steering() {
			return i
		}
		if first < 0 {
			first = i
		}
	}
	return first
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

func RestoreFollowUps(rows []contracts.QueuedMessage, sessionID string) bool {
	changed := false
	for i, row := range rows {
		if row.SessionID == sessionID && !row.Internal() && row.Steering() {
			rows[i].Delivery = contracts.DeliveryFollowUp
			changed = true
		}
	}
	return changed
}

// Coordinator instructions belong to the child execution that accepted them.
func DiscardCoordinatorMessages(rows []contracts.QueuedMessage, sessionID string) []contracts.QueuedMessage {
	return slices.DeleteFunc(rows, func(row contracts.QueuedMessage) bool {
		return row.SessionID == sessionID && row.Source == contracts.QueueCoordinator
	})
}
