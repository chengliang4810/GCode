package remote

import (
	"encoding/json"
	"slices"

	"gcode/internal/contracts"
)

// A short line costs much more as a DiffLine than in the source file. Page
// inside hunks, before marshaling, even when only one file changed.
const changePageLines = 4096

type changeBody struct {
	Before string `json:"before"`
	After  string `json:"after"`
	Counts []int  `json:"counts"`
	hunks  []hunkPages
}

type hunkPages struct {
	lines int
	pages [][]contracts.DiffLine
}

func largeChanges(changes []contracts.Change) bool {
	var text, lines int
	for _, c := range changes {
		text += len(c.OldContent) + len(c.NewContent)
		for _, h := range c.Hunks {
			lines += len(h.Lines)
		}
	}
	return text > partBytes || lines > changePageLines
}

// During a run, edit results travel in the tool blocks of message.changed.
// The order of non-nil diffs in the message is their order on the wire.
func messageChanges(m *contracts.Message) []contracts.Change {
	var changes []contracts.Change
	for _, block := range m.Blocks {
		if block.Tool != nil && block.Tool.Diff != nil {
			changes = append(changes, *block.Tool.Diff)
		}
	}
	return changes
}

func withMessageChanges(m *contracts.Message, changes []contracts.Change) *contracts.Message {
	out := *m
	out.Blocks = slices.Clone(m.Blocks)
	for i, block := range out.Blocks {
		if block.Tool != nil && block.Tool.Diff != nil {
			tool := *block.Tool
			tool.Diff = &changes[0]
			changes = changes[1:]
			out.Blocks[i].Tool = &tool
		}
	}
	return &out
}

func (w *projectionWriter) changes(changes []contracts.Change) error {
	for i := range changes {
		c := &changes[i]
		body := changeBody{Before: c.OldContent, After: c.NewContent, Counts: make([]int, len(c.Hunks))}
		c.OldContent, c.NewContent = "", ""
		c.Hunks = slices.Clone(c.Hunks)
		for j, h := range c.Hunks {
			body.Counts[j] = len(h.Lines)
		}
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if err := w.item(projectionKey{Change: i + 1}, data); err != nil {
			return err
		}
		for j, h := range c.Hunks {
			c.Hunks[j].Lines = h.Lines[:0:0]
			for page := range slices.Chunk(h.Lines, changePageLines) {
				data, err := json.Marshal(page)
				if err != nil {
					return err
				}
				if err := w.item(projectionKey{Change: i + 1, Hunk: j + 1}, data); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (b *projectionBodies) acceptChange(key projectionKey, data []byte) error {
	if key.Hunk == 0 {
		if key.Change != len(b.changes)+1 {
			return errInvalidProjection
		}
		var body changeBody
		if err := json.Unmarshal(data, &body); err != nil {
			return err
		}
		body.hunks = make([]hunkPages, len(body.Counts))
		b.changes = append(b.changes, body)
		return nil
	}
	if key.Change != len(b.changes) {
		return errInvalidProjection
	}
	body := &b.changes[key.Change-1]
	if key.Hunk > len(body.Counts) {
		return errInvalidProjection
	}
	j := key.Hunk - 1
	h := &body.hunks[j]
	if body.Counts[j] <= h.lines {
		return errInvalidProjection
	}
	want := min(changePageLines, body.Counts[j]-h.lines)
	page := make([]contracts.DiffLine, 0, want)
	if err := json.Unmarshal(data, &page); err != nil {
		return err
	}
	if len(page) != want {
		return errInvalidProjection
	}
	h.pages = append(h.pages, page)
	h.lines += len(page)
	return nil
}

func (b projectionBodies) restoreChanges(changes []contracts.Change) error {
	if len(changes) != len(b.changes) {
		return errInvalidProjection
	}
	for i, body := range b.changes {
		c := &changes[i]
		if c.OldContent != "" || c.NewContent != "" || len(c.Hunks) != len(body.Counts) {
			return errInvalidProjection
		}
		c.OldContent, c.NewContent = body.Before, body.After
		for j, count := range body.Counts {
			h := &c.Hunks[j]
			if len(h.Lines) != 0 || body.hunks[j].lines != count {
				return errInvalidProjection
			}
			// The mirror and subscribers can apply the same patch independently.
			if count > 0 {
				h.Lines = slices.Concat(body.hunks[j].pages...)
			}
		}
	}
	return nil
}
