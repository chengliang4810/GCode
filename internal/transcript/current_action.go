package transcript

import (
	"gcode/internal/contracts"
	"slices"
)

func ActionGlyph(block contracts.Block) string {
	_, _, glyph, ok := Title(block)
	if !ok {
		return "more-horizontal"
	}
	return glyph
}

// CurrentAction ignores finished calls, even if their results arrived out of order.
func CurrentAction(messages []contracts.Message, turnID string) contracts.Block {
	var turn []contracts.Block
	for _, m := range messages {
		if m.TurnID != turnID || m.Role != "assistant" {
			continue
		}
		if len(turn) == 0 {
			turn = slices.Clip(m.Blocks)
		} else {
			turn = append(turn, m.Blocks...)
		}
	}
	var running, last contracts.Block
	for _, block := range ResolvedActivity(turn) {
		if foregroundSubagentRunning(block.Subagent) {
			return block
		}
		if block.Subagent != nil && block.Subagent.Background {
			continue
		}
		if block.Tool != nil && block.Tool.Status == "running" {
			running = block
		}
		last = block
	}
	if running.Tool != nil {
		return running
	}
	if last.Kind == "reasoning" && last.FinishedAt.IsZero() {
		return last
	}
	return contracts.Block{}
}
