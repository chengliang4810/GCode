package hostkit

import (
	"gcode/internal/contracts"
	"gcode/internal/streamtext"
)

// 远程镜像只折叠快照和补丁。当前订阅在两次消息域更新之间还会收到助手消息和增量。
type liveReply struct {
	revision        uint64
	message         contracts.Message
	text, reasoning streamtext.Buffer
}

func (r *liveReply) apply(id string, e contracts.Event, snapshot func() contracts.Snapshot) {
	if id == "" {
		return
	}
	if e.Snapshot != nil && !e.MessagesUnchanged {
		*r = liveReply{revision: e.Snapshot.Revision}
		// 中途订阅时以随事件到达的首段为准，镜像可能已经折叠了后续的其他域。
		r.load(id, *e.Snapshot)
		return
	}
	if e.Revision <= r.revision {
		return
	}
	if e.Update != nil && e.Replaces(contracts.DomainMessages) {
		*r = liveReply{revision: e.Revision}
		return
	}
	if e.SessionID != id || e.RunID == "" {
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
			r.load(id, snapshot())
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

func (r *liveReply) merge(s contracts.Snapshot) contracts.Snapshot {
	m := r.message
	if m.ID == "" {
		return s
	}
	id := m.SessionID
	messages, ok := s.Messages[id]
	if !ok || contracts.ActiveRunID(s, id) != m.TurnID {
		return s
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].ID == m.ID {
			messages[i] = m
			return s
		}
	}
	s.Messages[id] = append(messages, m)
	return s
}
