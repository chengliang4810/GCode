package contracts

import (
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

func RetryableRunID(state Snapshot, sessionID string) string {
	if sessionID == "" {
		return ""
	}
	i := slices.IndexFunc(state.Sessions, func(session Session) bool { return session.ID == sessionID })
	if i < 0 {
		return ""
	}
	session := state.Sessions[i]
	if session.ManagedExecution() || session.Archived || session.Status == Working || session.Status == AwaitingInput {
		return ""
	}
	var latest Run
	for _, run := range state.Runs {
		if run.SessionID != sessionID {
			continue
		}
		switch run.Status {
		case RunStatusRunning, RunStatusStopping:
			return ""
		}
		if latest.ID == "" || !run.StartedAt.Before(latest.StartedAt) {
			latest = run
		}
	}
	if latest.Status == RunStatusFailed || latest.Status == RunStatusInterrupted {
		return latest.ID
	}
	return ""
}
