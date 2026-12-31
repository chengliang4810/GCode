package hostkit

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/projection"
	"gcode/internal/streamtext"
)

// 远程镜像可能已经收到后续帧。只在当前订阅的消费位置上叠加正文，避免把增量追加两次。
type watchProjection struct {
	base    contracts.Snapshot
	reply   liveReply
	offline bool
}

func (p *watchProjection) apply(id string, e contracts.Event) (bool, error) {
	if e.Kind == contracts.EventConnectionDisconnected {
		p.offline = true
		return true, nil
	}
	// 重放缺少消息替换与域补丁。回执由调用方处理，续接快照到达后再开放操作。
	if p.offline && e.Snapshot == nil {
		return false, nil
	}
	if e.Snapshot != nil || e.Update != nil {
		next, changed, err := projection.FoldEvent(p.base, e)
		if err != nil || !changed {
			return false, err
		}
		p.base = next
		p.offline = false
		if e.Replaces(contracts.DomainMessages) && !e.MessagesUnchanged {
			p.reply = liveReply{revision: next.Revision}
		}
		return true, nil
	}
	if id == "" {
		return false, nil
	}
	previous := p.reply.revision
	p.reply.apply(id, e, &p.base)
	return p.reply.revision != previous, nil
}

type liveReply struct {
	revision        uint64
	message         contracts.Message
	text, reasoning streamtext.Buffer
}

func (r *liveReply) apply(id string, e contracts.Event, base *contracts.Snapshot) {
	if e.Revision <= r.revision || e.SessionID != id || e.RunID == "" {
		return
	}
	switch e.Kind {
	case contracts.EventMessageChanged:
		m := e.Message
		if m != nil && m.SessionID == id && m.TurnID == e.RunID && m.Role == "assistant" && m.ID != "" {
			*r = liveReply{revision: e.Revision, message: m.Clone()}
		}
	case contracts.EventMessageDelta:
		if e.Text == "" || e.MessageID == "" || (e.BlockKind != "text" && e.BlockKind != "reasoning") {
			return
		}
		if r.message.ID == "" {
			r.load(id, *base)
		}
		if r.message.ID != e.MessageID || r.message.TurnID != e.RunID || !r.message.Streaming {
			return
		}
		buffer := &r.text
		if e.BlockKind == "reasoning" {
			buffer = &r.reasoning
		}
		block := r.message.StreamBlock(e.BlockKind, e.DeltaAt)
		block.Text = buffer.Append(block.Text, e.Text)
		r.revision = e.Revision
	}
}

func (r *liveReply) load(id string, s contracts.Snapshot) {
	runID := contracts.ActiveRunID(s, id)
	if runID == "" {
		return
	}
	messages := s.Messages[id]
	for i := len(messages) - 1; i >= 0; i-- {
		m := &messages[i]
		if m.SessionID == id && m.TurnID == runID && m.Role == "assistant" && m.Streaming {
			r.message = m.Clone()
			return
		}
	}
}

func (p *watchProjection) snapshot() contracts.Snapshot {
	s := p.base
	m := p.reply.message
	if m.ID == "" {
		return s
	}
	id := m.SessionID
	messages, ok := s.Messages[id]
	if !ok || contracts.ActiveRunID(s, id) != m.TurnID {
		return s
	}
	messages = slices.Clone(messages)
	s.Messages = map[string][]contracts.Message{id: messages}
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].ID == m.ID {
			messages[i] = m
			return s
		}
	}
	s.Messages[id] = append(messages, m)
	return s
}
