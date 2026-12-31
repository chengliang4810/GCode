package desktop

import (
	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
	"time"
)

type promptChip struct {
	ref    contracts.PromptReference
	bounds ui.Rect
}

func (a *App) promptReferencePreview(input ui.Element, prompt *promptEditor) {
	c := ui.Current()
	preview := ui.NewSignal("")
	var hovered *promptChip
	var cancel func()
	clear := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		hovered = nil
		preview.Set("")
	}
	input.OnPointerMove(func(x, y float32) {
		r := input.Bounds()
		at := ui.Point{X: r.X + x, Y: r.Y + y}
		for _, chip := range prompt.chips {
			if !chip.bounds.Contains(at) {
				continue
			}
			if hovered != chip {
				clear()
				hovered = chip
				cancel = c.After(450*time.Millisecond, func() { cancel = nil; preview.Set(a.referenceDescription(chip.ref)) })
			}
			return
		}
		clear()
	}).OnHover(func(in bool) {
		if !in {
			clear()
		}
	})
	ui.Watch(prompt.doc.Version, func(_, _ uint64) { clear() })
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.DynamicOn(preview.Get, func(text string) {
		if text == "" {
			return
		}
		ui.AttachTo(input, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6}, func(tip ui.Element) {
			tip.PassThrough(true).Role(ui.RoleTooltip)
			controlSidebarHoverCard(text, nil)
		})
	})
}

func (a *App) referenceDescription(ref contracts.PromptReference) string {
	label := a.promptReferenceLabel(ref)
	if ref.Kind == "session" {
		if row, ok := a.sessionByID(ref.ID); ok && row.Title != "" {
			label = row.Title
		}
		messages := a.state.Messages[ref.ID]
		for i := len(messages) - 1; i >= 0; i-- {
			m := messages[i]
			if m.Role != "user" && m.Role != "assistant" {
				continue
			}
			var lines []string
			for _, block := range m.Blocks {
				if block.Kind == "text" {
					lines = append(lines, block.Text)
				}
			}
			excerpt := strings.Join(strings.Fields(a.promptDisplay(strings.Join(lines, " "))), " ")
			if excerpt == "" {
				continue
			}
			if r := []rune(excerpt); len(r) > 160 {
				excerpt = string(r[:160]) + "…"
			}
			return label + "\n" + excerpt
		}
		return label
	}
	if label == ref.ID || label == "" {
		return ref.ID
	}
	return label + "\n" + ref.ID
}
