package desktop

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A rail tick belongs to a user entry and targets its block-list row, rather
// than its message index. The cache rebuilds it with the row projection.
type messageRailTick struct {
	ID            string
	Row           int
	Prompt, Reply string
}

func messageRailTicks(entries []contracts.Message, rows []conversationRow) []messageRailTick {
	count := 0
	for i := range entries {
		if entries[i].Role == "user" {
			count++
		}
	}
	if count == 0 {
		return nil
	}
	ticks := make([]messageRailTick, 0, count)
	current := -1
	row := 0
	for index := range entries {
		entry := &entries[index]
		if entry.Role == "user" {
			// Working groups may move, but never across a user message.
			for row < len(rows) && (!rows[row].User || rows[row].Message < index) {
				row++
			}
			current = -1
			if row == len(rows) || rows[row].Message != index {
				continue
			}
			ticks = append(ticks, messageRailTick{
				ID: entry.ID, Row: row, Prompt: railPromptPreview(entry.Blocks),
			})
			current = len(ticks) - 1
		} else if entry.Role == "assistant" && current >= 0 && ticks[current].Reply == "" {
			ticks[current].Reply = railReplyPreview(entry.Blocks)
		}
	}
	return ticks
}

func railPromptPreview(blocks []contracts.Block) string {
	var text, attachments []string
	for i := range blocks {
		block := &blocks[i]
		if block.Kind == "text" && strings.TrimSpace(block.Text) != "" {
			text = append(text, block.Text)
		}
		if block.Attachment != nil && block.Attachment.Name != "" {
			attachments = append(attachments, block.Attachment.Name)
		}
	}
	if len(text) == 0 {
		text = attachments
	}
	return railPreviewText(strings.Join(text, "\n\n"), 160)
}

func railReplyPreview(blocks []contracts.Block) string {
	for i := range blocks {
		block := &blocks[i]
		if block.Kind == "text" && strings.TrimSpace(block.Text) != "" {
			return railPreviewText(block.Text, 200)
		}
	}
	return ""
}

// Normalize free text while reading only the bounded preview prefix, including
// for a large or still-streaming response.
func railPreviewText(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := make([]rune, 0, min(len(text), limit+1))
	space := false
	for _, r := range text {
		if unicode.IsSpace(r) {
			space = len(runes) > 0
			continue
		}
		if space {
			runes = append(runes, ' ')
			space = false
		}
		runes = append(runes, r)
		if len(runes) > limit {
			return strings.TrimSpace(string(runes[:limit-1])) + "…"
		}
	}
	return string(runes)
}

type messageRailBucket struct{ Start, End int }

func messageRailBuckets(count int, height float32) []messageRailBucket {
	if count == 0 {
		return nil
	}
	s := design.MessageRail()
	capacity := max(1, int((height-2*s.VerticalMargin)/s.SlotHeight))
	capacity = min(capacity, s.MaxMarks, count)
	buckets := make([]messageRailBucket, capacity)
	for index := range buckets {
		buckets[index] = messageRailBucket{Start: index * count / capacity, End: (index + 1) * count / capacity}
	}
	return buckets
}

func activeMessageRailTick(ticks []messageRailTick, topRow int) int {
	return max(0, sort.Search(len(ticks), func(i int) bool { return ticks[i].Row > topRow })-1)
}

// A visible row can outlive several projections. Keep its measured bounds
// with the mounted message, independent of the current list of marks.
func (cache *transcriptCache) bindMessageRailRow(row ui.Element, id string) {
	if cache.railBounds == nil {
		cache.railBounds = make(map[string]ui.Rect)
	}
	visible := cache.railBounds
	row.DrawOver(func(_ *ui.Painter, bounds ui.Rect) { visible[id] = bounds })
	ui.OnCleanup(func() { delete(visible, id) })
}

func (a *App) messageRail(cache *transcriptCache, scroll *transcriptScroll, paneSize ui.Reader[ui.Size], prefix string) {
	ticks := cache.rail
	if len(ticks) < 2 {
		return
	}
	spec := design.MessageRail()
	reserve, _ := a.infoVisibility()
	visible := func() bool {
		v := scroll.viewport().bounds
		return v.W-reserve >= spec.MinContainerWidth && v.H > 0
	}
	active := func() int {
		v := scroll.viewport()
		index := activeMessageRailTick(ticks, v.first)
		// A preceding row can still touch the clip edge after ScrollTo.
		// Credit the prompt at the padded reading line in that case.
		readingLine := v.bounds.Y + transcriptListTopPadding + .5
		for next := index + 1; next < len(ticks); next++ {
			b := cache.railBounds[ticks[next].ID]
			if b.W <= 0 || b.H <= 0 || b.Y > readingLine {
				break
			}
			if b.Y+b.H > v.bounds.Y {
				index = next
			}
		}
		return index
	}
	ui.Show(visible, func() {
		ui.Column().Key(prefix+"message-rail").Style(style.Position(style.Absolute), style.Left(spec.Left), style.Top(0),
			style.Bottom(0), style.Width(spec.Width), style.Justify(style.Center), style.Align(style.Start)).
			Role(ui.RoleGroup).Label(tr("Conversation outline")).Children(func() {
			ui.DynamicOn(func() int { return len(messageRailBuckets(len(ticks), paneSize.Get().Height)) }, func(count int) {
				a.messageRailMarks(ticks, scroll, active, count, prefix)
			})
		})
	})
}

func (a *App) messageRailMarks(ticks []messageRailTick, scroll *transcriptScroll, active func() int, count int, prefix string) {
	hovered, focused := ui.NewSignal(-1), ui.NewSignal(-1)
	for index := range count {
		bucket := messageRailBucket{Start: index * len(ticks) / count, End: (index + 1) * len(ticks) / count}
		selected := func() bool {
			i := active()
			return i >= bucket.Start && i < bucket.End
		}
		representative := func() int {
			if selected() {
				return active()
			}
			return bucket.Start
		}
		prompt := func() string {
			if text := ticks[representative()].Prompt; text != "" {
				return text
			}
			return tr("Attachments")
		}
		label := func() string {
			return fmt.Sprintf(tr("Go to message %d: %s"), representative()+1, prompt())
		}
		preview := func() string { return prompt() + "\n" + ticks[representative()].Reply }
		button := controlMessageRailTick(label, selected, func(in bool) {
			if in {
				hovered.Set(index)
			} else if hovered.Peek() == index {
				hovered.Set(-1)
			}
		}).Key(prefix + fmt.Sprintf("message-rail-tick:%d", index)).Description(preview)
		button.OnClick(func() { scroll.jump(ticks[representative()].Row, style.Start, false) })
		ui.Watch(button.FocusVisible, func(in, _ bool) {
			if in {
				focused.Set(index)
			} else if focused.Peek() == index {
				focused.Set(-1)
			}
		})
		ui.Show(func() bool {
			if hovered.Get() >= 0 {
				return hovered.Get() == index
			}
			return focused.Get() == index
		}, func() {
			ui.AttachTo(button, ui.Placement{Side: ui.SideRight, Align: style.Center, Offset: design.MessageRail().PreviewGap, EdgeMargin: 8}, func(panel ui.Element) {
				panel.Key("message-rail-tooltip").PassThrough(true).Role(ui.RoleTooltip).Label(preview)
				ui.DynamicOn(representative, func(i int) {
					count := ""
					if bucket.End-bucket.Start > 1 {
						count = fmt.Sprintf(tr("%d prompts"), bucket.End-bucket.Start)
					}
					controlMessageRailPreview(prompt(), ticks[i].Reply, count)
				})
			})
		})
	}
}
