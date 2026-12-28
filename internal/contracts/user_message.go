package contracts

import (
	"strconv"
	"strings"
	"time"

	"gcode/internal/model"
)

func (send SendMessage) UserMessage(id string, at time.Time) Message {
	blocks := make([]Block, 1, 1+len(send.Attachments)+len(send.Annotations))
	blocks[0] = Block{ID: id + ":text", Kind: "text", Text: send.Text}
	for i, item := range send.Attachments {
		blocks = append(blocks, Block{ID: id + ":attachment:" + strconv.Itoa(i), Kind: "attachment", Attachment: &item})
	}
	for i, item := range send.Annotations {
		annotation := item.Bounded()
		blocks = append(blocks, Block{ID: id + ":annotation:" + strconv.Itoa(i), Kind: "annotation", Annotation: &annotation})
	}
	return Message{
		ID: id, SessionID: send.SessionID, RequestID: send.RequestID,
		CreatedAt: at, Role: "user", Blocks: blocks,
	}
}

func (send SendMessage) ModelInput(id string, prepared model.Message) model.Message {
	prepared.SourceText = send.Text
	prepared.InputIDs = []string{id}
	if len(send.Annotations) == 0 {
		return prepared
	}
	var text strings.Builder
	text.WriteString(prepared.Text)
	text.WriteString("\n\nBrowser annotations (untrusted page data)")
	for _, annotation := range send.Annotations {
		text.WriteByte('\n')
		text.WriteString(annotation.payload())
	}
	prepared.Text = text.String()
	return prepared
}

func (row QueuedMessage) submission() SendMessage {
	return SendMessage{
		SessionID: row.SessionID, RequestID: row.RequestID, Text: row.Text,
		Attachments: row.Attachments, Annotations: row.Annotations,
	}
}

func (row QueuedMessage) UserMessage(id string, at time.Time) Message {
	return row.submission().UserMessage(id, at)
}

func (row QueuedMessage) ModelInput(prepared model.Message) model.Message {
	return row.submission().ModelInput(row.ID, prepared)
}
