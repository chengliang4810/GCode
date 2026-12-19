package contracts

import "time"

func (m *Message) StreamBlock(kind string, at time.Time) *Block {
	if kind != "reasoning" {
		m.FinishThinking(at)
	}
	for i := range m.Blocks {
		if m.Blocks[i].Kind == kind {
			return &m.Blocks[i]
		}
	}
	block := Block{ID: m.ID + "-" + kind, Kind: kind}
	if kind == "reasoning" {
		block.StartedAt = at
	}
	m.Blocks = append(m.Blocks, block)
	return &m.Blocks[len(m.Blocks)-1]
}

func (m *Message) FinishThinking(at time.Time) {
	for i := range m.Blocks {
		b := &m.Blocks[i]
		if b.Kind == "reasoning" && !b.StartedAt.IsZero() && b.FinishedAt.IsZero() {
			b.FinishedAt = at
		}
	}
}
