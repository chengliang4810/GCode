package engine

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkReadSessionLargeMessage(b *testing.B) {
	messages := []contracts.Message{{
		ID: "large", Role: "assistant",
		Blocks: []contracts.Block{{Kind: "text", Text: strings.Repeat("a", 8<<20)}},
	}}
	b.ReportAllocs()
	for b.Loop() {
		page, err := pageSessionMessages(messages, "")
		if err != nil || len(page.Messages) != 1 || !page.Messages[0].Truncated {
			b.Fatalf("expected one truncated message: %v", err)
		}
	}
}
