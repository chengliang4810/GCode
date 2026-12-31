package session

import (
	"slices"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/compaction"
	"gcode/internal/streamtext"
)

type Reply struct {
	ID    string
	Index int
	text  [2]streamtext.Buffer
	prior [2]replyText
	start int
}

type replyText struct {
	index      int
	text       string
	finishedAt time.Time
}

func (r *Reply) Start(id string, index int) {
	*r = Reply{ID: id, Index: index}
}

// Only streamed text can be rolled back. A tool or subagent may receive
// independent updates while the next model response is in flight.
func (r *Reply) Continue(message *contracts.Message) {
	r.start = len(message.Blocks)
	for i, kind := range [...]string{"reasoning", "text"} {
		r.prior[i] = replyText{index: -1}
		for j := range message.Blocks {
			b := &message.Blocks[j]
			if b.Kind == kind {
				r.prior[i] = replyText{index: j, text: b.Text, finishedAt: b.FinishedAt}
				break
			}
		}
	}
	r.text = [2]streamtext.Buffer{}
}

func (r *Reply) Current(messages []contracts.Message) *contracts.Message {
	if r.ID == "" {
		return nil
	}
	if r.Index >= len(messages) || messages[r.Index].ID != r.ID {
		i := slices.IndexFunc(messages, func(m contracts.Message) bool { return m.ID == r.ID })
		if i < 0 {
			return nil
		}
		r.Index = i
	}
	return &messages[r.Index]
}

func (r *Reply) Retry(message *contracts.Message) {
	r.text = [2]streamtext.Buffer{}
	for _, prior := range r.prior {
		if prior.index >= 0 && prior.index < r.start {
			b := &message.Blocks[prior.index]
			b.Text, b.FinishedAt = prior.text, prior.finishedAt
		}
	}
	tail := slices.DeleteFunc(message.Blocks[r.start:], func(b contracts.Block) bool {
		return b.Kind == "reasoning" || b.Kind == "text"
	})
	message.Blocks = message.Blocks[:r.start+len(tail)]
	message.Streaming = true
}

func (r *Reply) Append(message *contracts.Message, delta agent.MessageDelta, publish func(contracts.Event)) {
	for i, part := range [...]struct{ kind, text string }{{"reasoning", delta.Reasoning}, {"text", delta.Text}} {
		if part.text == "" {
			continue
		}
		now := time.Now()
		block := message.StreamBlock(part.kind, now)
		block.Text = r.text[i].Append(block.Text, part.text)
		publish(contracts.Event{Kind: contracts.EventMessageDelta, SessionID: message.SessionID, RunID: message.TurnID, MessageID: message.ID, DeltaAt: now, BlockKind: part.kind, Text: part.text})
	}
}

func FinishReply(message *contracts.Message, event agent.MessageEnded, m model.Model, current contracts.ContextUsage) contracts.ContextUsage {
	message.FinishThinking(time.Now())
	usage := event.Usage
	message.Usage = contracts.Usage{InputTokens: usage.Input, OutputTokens: usage.Output, CachedTokens: usage.Cached, ContextLimit: m.ContextWindow, Cost: m.Estimate(usage)}
	reported := !event.CachedToolHandoff && (usage.Known || usage.Input > 0)
	if !reported && current.Tokens != nil {
		message.Usage.ContextTokens = int(*current.Tokens)
		return current
	}
	var next contracts.ContextUsage
	if reported {
		message.Usage.ContextTokens = usage.Input
		tokens := uint64(max(usage.Input, 0))
		next.Tokens = &tokens
		next.Sources = event.Sources
		next.Model = m.ID
	}
	if m.ContextWindow > 0 {
		window := uint64(m.ContextWindow)
		next.Window = &window
		next.Threshold = (compaction.Limits{Window: m.ContextWindow}).Threshold()
	}
	return next
}

func ReplaceDisplay(message *contracts.Message, text string) {
	replaced := false
	for i := range message.Blocks {
		if message.Blocks[i].Kind != "text" {
			continue
		}
		message.Blocks[i].Text = text
		replaced, text = true, ""
	}
	if !replaced && text != "" {
		message.Blocks = append(message.Blocks, contracts.Block{ID: contracts.NewID("block"), Kind: "text", Text: text})
	}
}
