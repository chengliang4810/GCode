package session

import (
	"fmt"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
)

func BenchmarkReplyRetryAfterTools(b *testing.B) {
	for _, count := range []int{1, 32, 128} {
		b.Run(fmt.Sprintf("tools=%d", count), func(b *testing.B) {
			m := contracts.Message{ID: "answer", Role: "assistant"}
			for i := range count {
				id := fmt.Sprint(i)
				m.Blocks = append(m.Blocks, contracts.Block{ID: id, Kind: "tool", Tool: &contracts.ToolCall{
					ID: id, Name: "read", Status: "completed",
				}})
			}
			var r Reply
			r.Start(m.ID, 0)
			b.ReportAllocs()
			for b.Loop() {
				r.Continue(&m)
				r.Append(&m, agent.MessageDelta{Text: "partial"}, func(contracts.Event) {})
				r.Retry(&m)
			}
			if len(m.Blocks) != count {
				b.Fatal("retry lost the committed tools")
			}
		})
	}
}
