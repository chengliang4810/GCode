package desktop

import (
	"maps"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/streamtext"
)

type transcriptStream struct {
	messageID  string
	ownedTail  *contracts.Message
	prefixTodo *todoWrite
	blocks     [2]streamtext.Buffer
}

func (a *App) applyTranscriptMessage(event contracts.Event) {
	session, id := event.SessionID, event.MessageID
	if event.Message != nil {
		id = event.Message.ID
	}
	before := a.state.Messages[session]
	last := len(before) - 1
	index := last
	if last >= 0 && before[last].ID != id {
		index = slices.IndexFunc(before, func(m contracts.Message) bool { return m.ID == id })
	}
	if index < 0 && event.Message == nil {
		return
	}
	tail := index >= 0 && index == last && (event.Message == nil || event.Kind == contracts.EventMessageChanged)
	stream := a.transcriptStreams[session]
	owned := tail && stream != nil && stream.messageID == id && stream.ownedTail == &before[last]
	if stream == nil || stream.messageID != id {
		stream = &transcriptStream{messageID: id}
	}
	if !owned {
		stream.prefixTodo = nil
	}
	var message contracts.Message
	if event.Message != nil {
		stream.blocks = [2]streamtext.Buffer{}
		message = event.Message.Clone()
	} else {
		message = before[index]
		message.Blocks = slices.Clone(message.Blocks)
		block := message.StreamBlock(event.BlockKind, event.DeltaAt)
		part := 0
		if event.BlockKind == "reasoning" {
			part = 1
		}
		block.Text = stream.blocks[part].Append(block.Text, event.Text)
	}

	// Only the UI's own last message slot may change in place. Blocks and
	// published snapshots stay immutable, including across multiple panes.
	var old contracts.Message
	if tail {
		old = before[last]
	}
	after := before
	if index < 0 {
		after = append(slices.Clip(before), message)
	} else {
		if !owned {
			after = slices.Clone(before)
		}
		after[index] = message
	}
	if !owned {
		if a.state.Messages == nil {
			a.state.Messages = make(map[string][]contracts.Message)
		} else {
			a.state.Messages = maps.Clone(a.state.Messages)
		}
		a.state.Messages[session] = after
	}
	delete(a.messageProjections, session)
	if message.Streaming && message.Role == "assistant" && (tail || index < 0) {
		if a.transcriptStreams == nil {
			a.transcriptStreams = make(map[string]*transcriptStream)
		}
		stream.ownedTail = &after[len(after)-1]
		a.transcriptStreams[session] = stream
	} else {
		delete(a.transcriptStreams, session)
	}
	if !tail {
		return
	}
	for _, cache := range a.paneTranscripts {
		if cache.session == session {
			cache.updateTail(event.Revision, before, after, old)
		}
	}
	if cache := a.sideTranscripts[session]; cache != nil {
		cache.updateTail(event.Revision, before, after, old)
	}
}
