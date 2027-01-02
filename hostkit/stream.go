package hostkit

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/projection"
	"gcode/internal/remote/wire"
	"gcode/internal/streamtext"
)

// 远程镜像可能已经收到后续帧。只在当前订阅的消费位置上叠加正文，避免把增量追加两次。
type watchProjection struct {
	base    contracts.Snapshot
	reply   liveReply
	offline bool
	history []item
}

func (p *watchProjection) apply(id string, e contracts.Event) (bool, error) {
	if e.Kind == contracts.EventConnectionDisconnected {
		p.offline = true
		p.history = nil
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
		p.history = nil
		p.offline = false
		if !e.MessagesUnchanged && (e.Replaces(contracts.DomainMessages) || p.reply.patchedBy(e.Update)) {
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

func (p *watchProjection) frame(id string, scope hostauth.Scope, work bool) (string, bool) {
	m := p.reply.message
	messages := p.base.Messages[id]
	last := len(messages) - 1
	if p.offline || !m.Streaming || m.SessionID != id || last < 1 ||
		messages[last].ID != m.ID || contracts.ActiveRunID(p.base, id) != m.TurnID {
		p.history = nil
		return project(p.snapshot(), id, scope, p.offline, work)
	}

	// 续写可能与前面的助手消息合并。只复用最近一组助手消息之前、无需计时或答题的行。
	start := last
	for start > 0 && messages[start-1].Role == "assistant" {
		start--
	}
	v := view{SessionID: id, Messages: p.history}
	if v.Messages == nil {
		v.Messages = []item{}
		general := p.base.Settings.General
		live, prompt := v.appendMessages(messages[:start], general.CompactMode, general.AutoExpandToolGroups)
		if live || prompt >= 0 {
			return project(p.snapshot(), id, scope, p.offline, work)
		}
	}
	kept := len(v.Messages)
	tail := make([]contracts.Message, len(messages)-start)
	copy(tail, messages[start:last])
	tail[len(tail)-1] = m
	frame, live := v.encode(p.base, scope, work, tail)
	clear(v.Messages[kept:])
	p.history = v.Messages[:kept]
	return frame, live
}

type liveReply struct {
	revision        uint64
	message         contracts.Message
	text, reasoning streamtext.Buffer
}

func (r *liveReply) patchedBy(update contracts.StateUpdate) bool {
	patch, ok := update.(*wire.PatchSet)
	if !ok || r.message.ID == "" || patch.Revision < r.revision {
		return false
	}
	// 其他会话或历史条目的更新不包含这条回复尚未写入快照的增量。
	return slices.ContainsFunc(patch.Ops, func(op wire.PatchOp) bool {
		return op.Domain == contracts.DomainMessages && op.SessionID == r.message.SessionID && op.ID == r.message.ID
	})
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
