package tree

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkJournalProject(b *testing.B) {
	for _, saves := range []int{1, 64, 256} {
		b.Run(fmt.Sprintf("K256-S%d", saves), func(b *testing.B) {
			header := Header{ID: "session", RootID: "root"}
			message := contracts.Message{ID: "reply", Role: "assistant", Blocks: []contracts.Block{{Kind: "text"}}}
			text := strings.Repeat("abcdefghijklmno ", 16<<10)
			var file bytes.Buffer
			var rev Revision
			var want []byte
			for i := 1; i <= saves; i++ {
				message.Blocks[0].Text = text[:len(text)*i/saves]
				row, err := json.Marshal(message)
				if err != nil {
					b.Fatal(err)
				}
				batch := Begin(header, rev, "")
				batch.Set(Message, []json.RawMessage{row})
				rev = batch.Finish()
				if err := batch.Write(&file); err != nil {
					b.Fatal(err)
				}
				want = row
			}
			doc, err := Parse(file.Bytes(), header.ID, header.RootID)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			var state State
			for b.Loop() {
				state, _, err = doc.Project(rev.Head)
				if err != nil {
					b.Fatal(err)
				}
			}
			if len(state[Message]) != 1 || !bytes.Equal(state[Message][0], want) {
				b.Fatal("replayed message differs from the final save")
			}
		})
	}
}
