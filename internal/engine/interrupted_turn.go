package engine

import (
	"errors"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// The enclosing send transaction restores the transcript and both execution
// histories if the replacement cannot be prepared or persisted.
func (e *Engine) replaceUserMessageLocked(send *contracts.SendRequest) error {
	id := send.SessionID
	ix := e.sessionIndex(id)
	if ix < 0 || e.runs[id] != nil || send.Delivery != "" || send.Checkout != nil ||
		!contracts.CanEditUserMessages(e.state.Sessions[ix]) {
		return errors.New("this message cannot be edited right now")
	}
	messages := e.state.Messages[id]
	at := contracts.UserMessageIndex(messages, send.ReplaceMessageID)
	if at < 0 {
		return errors.New("this message cannot be edited right now")
	}
	for _, team := range e.state.TeamRuns {
		if team.SessionID == id && slices.ContainsFunc(messages[at:], func(message contracts.Message) bool {
			return message.ID == team.MessageID
		}) {
			return errors.New("this message anchors a team run; send a follow-up to revise the request")
		}
	}

	history, view := e.history[id], e.context[id]
	h := executionInputForEdit(history, messages, at)
	if h < 0 {
		return errors.New("the original message is no longer available in execution history")
	}
	inputIDs := history[h].InputIDs
	v := slices.IndexFunc(view, func(message model.Message) bool {
		return message.UserInput && slices.Equal(message.InputIDs, inputIDs)
	})
	if v < 0 || slices.ContainsFunc(view[v+1:], func(m model.Message) bool { return m.Summary }) {
		return errors.New("the original message cannot be edited after context compaction")
	}

	send.Attachments, send.Annotations = nil, nil
	for _, b := range messages[at].Blocks {
		if b.Attachment != nil {
			send.Attachments = append(send.Attachments, *b.Attachment)
		}
		if b.Annotation != nil {
			send.Annotations = append(send.Annotations, *b.Annotation)
		}
	}
	e.history[id] = history[:h:h]
	e.context[id] = view[:v:v]
	e.state.Messages[id] = messages[:at:at]
	return nil
}

func executionInputForEdit(history []model.Message, messages []contracts.Message, at int) int {
	target := messages[at]
	targetText := contracts.MessageText(target)
	for i, input := range history {
		if input.UserInput && len(input.InputIDs) == 1 && input.InputIDs[0] == target.ID &&
			input.SourceText == targetText {
			return i
		}
	}

	// Existing records have independent display and execution IDs. Match the
	// complete user-input sequence so repeated text cannot select another turn.
	display := slices.DeleteFunc(slices.Clone(messages), func(m contracts.Message) bool { return m.Role != "user" })
	displayAt, match := 0, -1
	for i, input := range history {
		if !input.UserInput {
			continue
		}
		if displayAt >= len(display) || len(input.InputIDs) != 1 ||
			input.SourceText != contracts.MessageText(display[displayAt]) {
			return -1
		}
		if display[displayAt].ID == target.ID {
			match = i
		}
		displayAt++
	}
	if displayAt != len(display) {
		return -1
	}
	return match
}
