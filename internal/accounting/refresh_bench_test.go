package accounting

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func BenchmarkRefreshLongConversation(b *testing.B) {
	for _, turns := range []int{20, 200} {
		b.Run(fmt.Sprintf("turns=%d", turns), func(b *testing.B) {
			start := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
			state := contracts.Snapshot{Sessions: []contracts.Session{{ID: "session"}}, Messages: map[string][]contracts.Message{}}
			for turn := range turns {
				id := fmt.Sprint(turn)
				end := start.Add(time.Duration(turn+1) * time.Second)
				state.Runs = append(state.Runs, contracts.Run{ID: id, SessionID: "session", StartedAt: start, FinishedAt: &end, Status: "completed"})
				state.ModelRequests = append(state.ModelRequests, contracts.ModelRequest{SessionID: "session", TurnID: id, ModelID: "model", Usage: model.Usage{Known: true, Input: 100, Output: 20}})
				for message := range 15 {
					state.Messages["session"] = append(state.Messages["session"], contracts.Message{ID: fmt.Sprintf("%s-%d", id, message), SessionID: "session", TurnID: id, Role: "assistant", ModelID: "model"})
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				Refresh(&state, []string{"session"})
			}
		})
	}
}
