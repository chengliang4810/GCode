package engine

import (
	"errors"
	"slices"
)

// Each slot identifies one before/after string in this immutable record.
// Paths, status, hunks and the identity of each edit stay on their own records.
type storedChangeText struct {
	Text  string `json:"text"`
	Slots []int  `json:"slots"`
}

const minSharedChangeText = 256

// Slot order is part of the record format: session changes, then each message's
// tool diffs followed by its reply changes. Within each pair, before precedes after.
// Detach only the containers whose strings the writer replaces. Hunks are read-only.
func (d *sessionDisk) visitChangeTexts(detach bool, visit func(int, *string)) {
	slot := 0
	pair := func(before, after *string) {
		visit(slot, before)
		visit(slot+1, after)
		slot += 2
	}
	if detach {
		d.Changes = slices.Clone(d.Changes)
		d.Messages = slices.Clone(d.Messages)
	}
	for i := range d.Changes {
		change := &d.Changes[i]
		pair(&change.OldContent, &change.NewContent)
	}
	for i := range d.Messages {
		m := &d.Messages[i]
		detachBlocks := detach
		for j, b := range m.Blocks {
			if b.Tool == nil || b.Tool.Diff == nil {
				continue
			}
			if detach {
				if detachBlocks {
					m.Blocks = slices.Clone(m.Blocks)
					detachBlocks = false
				}
				tool, diff := *b.Tool, *b.Tool.Diff
				tool.Diff = &diff
				m.Blocks[j].Tool = &tool
			}
			diff := m.Blocks[j].Tool.Diff
			pair(&diff.OldContent, &diff.NewContent)
		}
		if detach {
			m.FileChanges = slices.Clone(m.FileChanges)
		}
		for j := range m.FileChanges {
			change := &m.FileChanges[j]
			pair(&change.Before, &change.After)
		}
	}
}

func (d *sessionDisk) packChangeTexts() {
	counts := make(map[string]int)
	duplicates := false
	d.visitChangeTexts(false, func(_ int, text *string) {
		if len(*text) >= minSharedChangeText {
			counts[*text]++
			duplicates = duplicates || counts[*text] > 1
		}
	})
	if !duplicates {
		return
	}
	rows := make(map[string]int)
	d.visitChangeTexts(true, func(slot int, text *string) {
		if counts[*text] < 2 {
			return
		}
		i, ok := rows[*text]
		if !ok {
			i = len(d.ChangeTexts)
			rows[*text] = i
			d.ChangeTexts = append(d.ChangeTexts, storedChangeText{Text: *text})
		}
		d.ChangeTexts[i].Slots = append(d.ChangeTexts[i].Slots, slot)
		*text = ""
	})
}

func (d *sessionDisk) unpackChangeTexts() error {
	if len(d.ChangeTexts) == 0 {
		return nil
	}
	pending := make(map[int]string)
	for _, row := range d.ChangeTexts {
		if len(row.Slots) < 2 || row.Text == "" {
			return errors.New("invalid shared file version")
		}
		for _, slot := range row.Slots {
			if slot < 0 || pending[slot] != "" {
				return errors.New("invalid shared file version slot")
			}
			pending[slot] = row.Text
		}
	}
	d.visitChangeTexts(false, func(slot int, text *string) {
		if value, ok := pending[slot]; ok && *text == "" {
			*text = value
			delete(pending, slot)
		}
	})
	if len(pending) != 0 {
		return errors.New("shared file version does not match a vacant slot")
	}
	d.ChangeTexts = nil
	return nil
}
