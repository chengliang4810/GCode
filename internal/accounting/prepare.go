package accounting

import (
	"slices"

	"gcode/internal/contracts"
)

func Prepare(state *contracts.Snapshot, attempts Attempts, dirty []string) {
	Refresh(state, attempts, dirty)
	if len(dirty) == 0 {
		return
	}
	times := make(map[string]map[string]int64, len(dirty))
	for _, id := range dirty {
		times[id] = make(map[string]int64)
	}
	for i := range state.Runs {
		run := &state.Runs[i]
		if done := times[run.SessionID]; done != nil && run.Status != contracts.RunStatusRunning {
			done[run.ID] = run.DurationMS
		}
		metrics, exists := state.Metrics[run.SessionID]
		if !exists {
			continue
		}
		if turn, exists := metrics.Turns[run.ID]; exists {
			run.Summary = turn.Activity
		}
	}
	for _, id := range dirty {
		messages, loaded := state.Messages[id]
		if !loaded {
			continue
		}
		copied := false
		for i := range messages {
			ms, exists := times[id][messages[i].TurnID]
			if !exists || messages[i].DurationMS == ms {
				continue
			}
			if !copied {
				messages = slices.Clone(messages)
				state.Messages[id] = messages
				copied = true
			}
			messages[i].DurationMS = ms
		}
	}
}
