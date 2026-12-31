package transcript

import (
	"slices"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkEntriesContinuedTurn(b *testing.B) {
	messages := make([]contracts.Message, 128)
	for i := range messages {
		messages[i] = contracts.Message{
			Role: "assistant", TurnID: "turn",
			Blocks: []contracts.Block{{Kind: "text", Text: "progress"}},
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		entries := slices.AppendSeq(make([]contracts.Message, 0, len(messages)), Entries(messages))
		if len(entries) != 1 || len(entries[0].Blocks) != len(messages) {
			b.Fatal("continued turn lost blocks")
		}
	}
}
