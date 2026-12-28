package remote

import (
	"maps"
	"slices"

	"gcode/internal/contracts"
)

// Browser pixels travel only through the separately authorized frame route.
func remoteBrowserMessage(m *contracts.Message) *contracts.Message {
	out := m
	for i := range m.Blocks {
		b := &m.Blocks[i]
		if b.Attachment == nil || b.Tool == nil || b.Tool.Name != "browser_screenshot" {
			continue
		}
		if out == m {
			projected := *m
			projected.Blocks = slices.Clone(m.Blocks)
			out = &projected
		}
		out.Blocks[i].Attachment = nil
	}
	return out
}

func projectBrowserPreviews(snapshot *contracts.Snapshot) {
	var projected map[string][]contracts.Message
	for id, list := range snapshot.Messages {
		var changed []contracts.Message
		for i := range list {
			m := remoteBrowserMessage(&list[i])
			if m == &list[i] {
				continue
			}
			if changed == nil {
				changed = slices.Clone(list)
			}
			changed[i] = *m
		}
		if changed != nil {
			if projected == nil {
				projected = maps.Clone(snapshot.Messages)
			}
			projected[id] = changed
		}
	}
	if projected != nil {
		snapshot.Messages = projected
	}
}
