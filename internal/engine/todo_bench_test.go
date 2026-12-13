package engine

import (
	"strconv"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkTranscriptSnapshot(b *testing.B) {
	list := make([]contracts.Message, 4096)
	for i := range list {
		list[i] = contracts.Message{
			ID: strconv.Itoa(i), SessionID: "s", Role: "assistant",
			Blocks: []contracts.Block{{Kind: "text", Text: "response"}},
		}
	}
	e := &Engine{state: contracts.Snapshot{Messages: map[string][]contracts.Message{"s": list}}}
	b.Run("projection", func(b *testing.B) {
		for b.Loop() {
			e.snapshotProjectionLocked("s")
		}
	})
	b.Run("subscriber", func(b *testing.B) {
		for b.Loop() {
			e.snapshotLocked("s")
		}
	})
}
