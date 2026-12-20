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
			attempts := make(Attempts)
			state := contracts.Snapshot{Sessions: []contracts.Session{{ID: "session"}}, Messages: map[string][]contracts.Message{}}
			for turn := range turns {
				id := fmt.Sprint(turn)
				end := start.Add(time.Duration(turn+1) * time.Second)
				state.Runs = append(state.Runs, contracts.Run{ID: id, SessionID: "session", StartedAt: start, FinishedAt: &end, Status: "completed"})
				attempts.Record("session", Attempt{TurnID: id, ModelID: "model", Usage: model.Usage{Known: true, Input: 100, Output: 20}})
				for message := range 15 {
					state.Messages["session"] = append(state.Messages["session"], contracts.Message{ID: fmt.Sprintf("%s-%d", id, message), SessionID: "session", TurnID: id, Role: "assistant", ModelID: "model"})
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				Refresh(&state, attempts, []string{"session"})
			}
		})
	}
}

func BenchmarkRefreshOneOfManySessions(b *testing.B) {
	attempts := make(Attempts)
	s := contracts.Snapshot{Messages: make(map[string][]contracts.Message)}
	for n := range 100 {
		id := fmt.Sprint(n)
		s.Sessions = append(s.Sessions, contracts.Session{ID: id})
		s.Messages[id] = nil
		for i := range 200 {
			attempts.Record(id, Attempt{TurnID: fmt.Sprint(i), ModelID: "model", Usage: model.Usage{Known: true, Input: 100, Output: 20}})
		}
	}
	selected := []string{"10"}
	Refresh(&s, attempts, selected)
	b.Run("refresh", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			Refresh(&s, attempts, selected)
		}
	})
	b.Run("projection", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			contracts.CloneSnapshot(contracts.SessionProjection(s, selected))
		}
	})
}
