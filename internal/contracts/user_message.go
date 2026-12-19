package contracts

import (
	"strconv"
	"time"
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

func (row QueuedMessage) UserMessage(id string, at time.Time) Message {
	input := SendMessage{
		SessionID: row.SessionID, RequestID: row.RequestID, Text: row.Text,
		Attachments: row.Attachments, Annotations: row.Annotations,
	}
	return input.UserMessage(id, at)
}
