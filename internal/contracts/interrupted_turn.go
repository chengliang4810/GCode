package contracts

import (
	"errors"
	"slices"
	"strings"
)

// EditableTurnMessage returns the transcript anchor of the latest stopped or failed run.
func EditableTurnMessage(session Session, messages []Message, runs []Run) int {
	if session.ID == "" || session.Archived || session.SubagentType != "" || session.Goal != nil {
		return -1
	}
	var status string
	switch {
	case session.Status == Idle && session.LastOutcome == "interrupted":
		status = RunStatusInterrupted
	case session.LastOutcome == "failed" && session.Status != Working && session.Status != AwaitingInput:
		// Acknowledging a failure returns the session to idle, so a seen
		// failure keeps the same edit anchor an unseen one has. Only a run in
		// flight takes the anchor away.
		status = RunStatusFailed
	default:
		return -1
	}
	var latest Run
	for _, run := range slices.Backward(runs) {
		if run.SessionID == session.ID {
			latest = run
			break
		}
	}
	if latest.Status != status {
		return -1
	}
	for i, m := range slices.Backward(messages) {
		if m.Role != "user" {
			continue
		}
		if m.TurnID == latest.ID || latest.RequestID != "" && (m.RequestID == latest.RequestID || m.ID == latest.RequestID) {
			return i
		}
		break
	}
	return -1
}

// CanEditUserMessages reports whether the conversation can accept a replacement.
func CanEditUserMessages(session Session) bool {
	return session.ID != "" && !session.Archived && session.SubagentType == "" && session.Goal == nil &&
		session.Status != Working && session.Status != AwaitingInput
}

// UserMessageIndex locates a user message in its original transcript.
func UserMessageIndex(messages []Message, id string) int {
	return slices.IndexFunc(messages, func(message Message) bool {
		return message.ID == id && message.Role == "user"
	})
}

// MessageText returns the source text of the message blocks in order.
func MessageText(message Message) string {
	var parts []string
	for _, block := range message.Blocks {
		if block.Kind == "text" && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

var ErrRunChanged = errors.New("the target run is no longer available")

func (s Snapshot) LatestRun(sessionID string) (Run, bool) {
	var latest Run
	for _, run := range s.Runs {
		if run.SessionID == sessionID && (latest.ID == "" || !run.StartedAt.Before(latest.StartedAt)) {
			latest = run
		}
	}
	return latest, latest.ID != ""
}

func ActiveRunID(state Snapshot, sessionID string) string {
	if run, ok := state.LatestRun(sessionID); ok && run.Status == RunStatusRunning {
		return run.ID
	}
	return ""
}

func (c *SendMessage) SetActiveDelivery(state Snapshot, choice string) {
	c.Delivery = state.Settings.General.ActiveDelivery(choice)
	if c.Delivery == DeliverySteer {
		c.RunID = ActiveRunID(state, c.SessionID)
	}
}

func RetryableRunID(state Snapshot, sessionID string) string {
	i := state.SessionIndex(sessionID)
	if sessionID == "" || i < 0 {
		return ""
	}
	session := state.Sessions[i]
	if session.ManagedExecution() || session.Archived || session.Status == Working || session.Status == AwaitingInput {
		return ""
	}
	latest, _ := state.LatestRun(sessionID)
	if latest.Status == RunStatusFailed || latest.Status == RunStatusInterrupted {
		return latest.ID
	}
	return ""
}
