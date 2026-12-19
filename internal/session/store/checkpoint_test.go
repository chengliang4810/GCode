package store

import (
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkMutationCheckpoint(b *testing.B) {
	state := contracts.Snapshot{Files: make([]contracts.File, 50000), Messages: make(map[string][]contracts.Message)}
	for _, id := range []string{"one", "two", "three", "four"} {
		state.Sessions = append(state.Sessions, contracts.Session{ID: id})
		for range 500 {
			state.Messages[id] = append(state.Messages[id], contracts.Message{SessionID: id, Blocks: []contracts.Block{{Kind: "text", Text: "content"}}})
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		checkpoint(state)
	}
}
