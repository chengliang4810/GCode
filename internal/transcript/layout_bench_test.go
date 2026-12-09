package transcript

import (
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
		Entries(messages)
	}
}
