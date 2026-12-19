package engine

import (
	"errors"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// The enclosing send transaction restores the transcript and both execution
// histories if the replacement cannot be prepared or persisted.
func (e *Engine) replaceUserMessageLocked(send *contracts.SendMessage) error {
	id := send.SessionID
	ix := e.state.SessionIndex(id)
	if ix < 0 || e.runs[id] != nil || send.Delivery != "" || send.Checkout != nil ||
		!contracts.CanEditUserMessages(e.state.Sessions[ix]) {
		return errors.New("this message cannot be edited right now")
	}
	messages := e.state.Messages[id]
	at := contracts.UserMessageIndex(messages, send.ReplaceMessageID)
	if at < 0 {
		return errors.New("this message cannot be edited right now")
	}

	history, view := e.journal.Transcripts[id].History, e.journal.Transcripts[id].Context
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

	send.Annotations = nil
	for _, b := range messages[at].Blocks {
		if b.Annotation != nil {
			send.Annotations = append(send.Annotations, *b.Annotation)
		}
	}
	e.journal.Transcripts[id].History = history[:h:h]
	e.journal.Transcripts[id].Context = view[:v:v]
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
	return -1
}
