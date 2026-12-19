package store

import (
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (r *Repository) AppendMessage(message contracts.Message) {
	id := message.SessionID
	r.state.Messages[id] = append(r.state.Messages[id], message)
}

func (r *Repository) RecordInput(send contracts.SendMessage, input model.Message) string {
	message := send.UserMessage(contracts.NewID("message"), time.Now())
	r.AppendMessage(message)
	input.SourceText = send.Text
	input.InputIDs = []string{message.ID}
	r.Transcripts[send.SessionID].Append(input)
	return message.ID
}
