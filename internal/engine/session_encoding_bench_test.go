package engine

import (
	"fmt"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func BenchmarkSessionRecordProgressEncoding(b *testing.B) {
	core := &Engine{}
	disk := sessionDisk{SessionID: "bench", Messages: make([]contracts.Message, 1000), History: make([]model.Message, 1000)}
	text := strings.Repeat("retained history <json> ", 40)
	for i := range disk.Messages {
		disk.Messages[i] = contracts.Message{ID: fmt.Sprint(i), Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: text}}}
		disk.History[i] = model.Message{Role: "assistant", Text: text}
	}
	disk.Context = model.CloneMessages(disk.History)
	b.ReportAllocs()
	for b.Loop() {
		// Progress mutates the current display message without changing the
		// previous completed exchanges, as with streaming model output.
		disk.Messages[len(disk.Messages)-1].Usage.InputTokens++
		if _, err := core.marshalSessionRecord(disk); err != nil {
			b.Fatal(err)
		}
	}
}
