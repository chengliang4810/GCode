package transcript

import (
	"iter"
	"strings"

	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
)

// LayoutRow is one row of the presentation projection of one continuation-joined
// message. It follows rows_for_entry in the pinned GPUI source: ordinary work
// forms a tree; compact mode moves narration into that tree as progress updates.
// DTO order is authoritative, including input/error rows interleaved with work.
// A standalone row references its immutable message block rather than copying it.
type LayoutRow struct {
	ID       string
	Block    *contracts.Block
	Activity []contracts.Block
	Summary  contracts.ActivitySummary
	LiveTail bool
	Compact  bool
}

// Entries 按顺序合并相邻的助手续写。单条消息的内容块仍由快照持有。
func Entries(messages []contracts.Message) iter.Seq[contracts.Message] {
	return func(yield func(contracts.Message) bool) {
		for rest := messages; len(rest) > 0; {
			n, size := 1, len(rest[0].Blocks)
			for n < len(rest) && continuesEntry(&rest[0], &rest[n], rest[n-1].ID) {
				size += len(rest[n].Blocks)
				n++
			}
			if n == 1 {
				if !yield(rest[0]) {
					return
				}
			} else if !yield(joinEntries(rest[:n], size)) {
				return
			}
			rest = rest[n:]
		}
	}
}

func joinEntries(messages []contracts.Message, size int) contracts.Message {
	entry := messages[0]
	entry.Blocks = append(make([]contracts.Block, 0, size), entry.Blocks...)
	for i := 1; i < len(messages); i++ {
		next := &messages[i]
		entry.Blocks = append(entry.Blocks, next.Blocks...)
		entry.Streaming = next.Streaming
		if len(next.FileChanges) > 0 {
			entry.FileChanges = next.FileChanges
		}
		entry.DurationMS = max(entry.DurationMS, next.DurationMS)
		entry.Usage.InputTokens += next.Usage.InputTokens
		entry.Usage.OutputTokens += next.Usage.OutputTokens
		entry.Usage.CachedTokens += next.Usage.CachedTokens
		entry.Usage.Cost.Add(next.Usage.Cost)
		entry.Usage.ContextTokens = next.Usage.ContextTokens
		entry.Usage.ContextLimit = next.Usage.ContextLimit
	}
	return entry
}

func continuesEntry(entry, next *contracts.Message, previousID string) bool {
	return entry.Role == "assistant" && next.Role == "assistant" &&
		((next.TurnID != "" && next.TurnID == entry.TurnID) ||
			(next.ContinuationOf != "" && next.ContinuationOf == previousID))
}

// LayoutRows projects the blocks of one joined entry in normal or compact mode.
func LayoutRows(message contracts.Message, compact bool) []LayoutRow {
	blocks := ResolvedActivity(message.Blocks)
	rows := make([]LayoutRow, 0, len(blocks))
	var work []contracts.Block
	groupPosition, groupLast := -1, -1
	flush := func() {
		if len(work) == 0 {
			return
		}
		rows = append(rows, LayoutRow{
			ID: message.ID + ":activity:" + work[0].ID, Activity: work, Summary: contracts.SummarizeActivity(work),
			LiveTail: message.Streaming && groupLast == len(blocks)-1,
			Compact:  compact,
		})
		work = nil
		groupPosition = -1
	}
	// This deliberately uses the source's trailing text-run boundary, not the
	// last tool position: a generated image may follow a final text reply.
	replyStart := -1
	if compact && !message.Streaming {
		for i := len(blocks) - 1; i >= 0; i-- {
			if blocks[i].Kind == "text" && strings.TrimSpace(blocks[i].Text) != "" {
				replyStart = i
				for replyStart > 0 && blocks[replyStart-1].Kind == "text" && strings.TrimSpace(blocks[replyStart-1].Text) != "" {
					replyStart--
				}
				break
			}
		}
	}
	for i := range blocks {
		block := &blocks[i]
		if block.Kind == "html-render" {
			// This is a view-only kind. Never execute a stored block with that name.
			continue
		}
		if message.Role == "assistant" && publishedHTML(block) {
			block = &contracts.Block{ID: block.ID, Kind: "html-render", Text: block.Tool.Summary, Attachment: block.Attachment}
		}
		if block.Tool != nil && block.Tool.IsQuestion() {
			if !block.Tool.Failed() {
				continue
			}
			block = &contracts.Block{ID: block.ID, Kind: "error", Text: block.Tool.Output}
		}
		if block.Subagent != nil {
			flush()
			rows = append(rows, LayoutRow{ID: message.ID + ":" + block.ID, Block: block})
			continue
		}
		ordinary := block.Tool != nil || block.Hook != nil || block.Kind == "reasoning"
		note := compact && block.Kind == "text" && (replyStart < 0 || i < replyStart)
		if ordinary || note {
			if (block.Kind == "text" || block.Kind == "reasoning") && strings.TrimSpace(block.Text) == "" {
				continue
			}
			if compact && groupPosition < 0 {
				groupPosition = len(rows)
			}
			work = append(work, *block)
			groupLast = i
			continue
		}
		if !compact {
			flush()
		}
		if (block.Kind == "text" || block.Kind == "reasoning") && strings.TrimSpace(block.Text) == "" {
			continue
		}
		rows = append(rows, LayoutRow{ID: message.ID + ":" + block.ID, Block: block})
	}
	if compact && len(work) > 0 {
		group := LayoutRow{ID: message.ID + ":activity:" + work[0].ID, Activity: work, Summary: contracts.SummarizeActivity(work), Compact: true}
		rows = append(rows, LayoutRow{})
		copy(rows[groupPosition+1:], rows[groupPosition:])
		rows[groupPosition] = group
	} else {
		flush()
	}
	return rows
}

func publishedHTML(block *contracts.Block) bool {
	tool, file := block.Tool, block.Attachment
	return block.Kind == "tool" && tool != nil && tool.Name == "html_render" &&
		tool.Status == "completed" && !tool.Failed() && file != nil && file.MIME == "text/html" &&
		attachmentio.ValidComponent(file.ID) && attachmentio.ValidComponent(file.StorageRootID) &&
		file.AssetRef == attachmentio.ManagedRef(file.StorageRootID, file.ID)
}

// WorkingGroup returns the index of the most recent activity group in the
// streaming turn, or -1 if it has none. position supplies each row's entry
// index and whether that row is an activity group.
func WorkingGroup(entries []contracts.Message, rowCount int, position func(int) (entry int, activity bool)) int {
	for i := len(entries) - 1; i >= 0; i-- {
		active := entries[i]
		if active.Role != "assistant" {
			continue
		}
		if !active.Streaming {
			break
		}
		for j := rowCount - 1; j >= 0; j-- {
			message, activity := position(j)
			if message > i {
				continue
			}
			entry := entries[message]
			if entry.Role == "assistant" && message != i && (active.TurnID == "" || entry.TurnID != active.TurnID) {
				break
			}
			if activity {
				return j
			}
		}
		break
	}
	return -1
}

// ResolvedActivity keeps the first timeline position and the latest typed
// payload when an adapter emits a separate result block for a tool call.
func ResolvedActivity(blocks []contracts.Block) []contracts.Block {
	var result []contracts.Block
	var positions map[string]int
	for index, block := range blocks {
		if block.Tool != nil && block.Tool.ID != "" {
			if i, exists := positions[block.Tool.ID]; exists {
				if result == nil {
					result = make([]contracts.Block, index, len(blocks)-1)
					copy(result, blocks[:index])
				}
				block.ID = result[i].ID
				result[i] = block
				continue
			}
			if positions == nil {
				positions = make(map[string]int)
			}
			position := index
			if result != nil {
				position = len(result)
			}
			positions[block.Tool.ID] = position
		}
		if result != nil {
			result = append(result, block)
		}
	}
	if result == nil {
		return blocks
	}
	return result
}
