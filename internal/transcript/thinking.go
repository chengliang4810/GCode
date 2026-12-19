package transcript

import "gcode/internal/contracts"

func LiveThinking(message contracts.Message, activity []contracts.Block, mode string) bool {
	if mode != "auto" || !message.Streaming || len(activity) == 0 || len(message.Blocks) == 0 {
		return false
	}
	last := activity[len(activity)-1]
	return last.Kind == "reasoning" && last.FinishedAt.IsZero() && last.ID == message.Blocks[len(message.Blocks)-1].ID
}
