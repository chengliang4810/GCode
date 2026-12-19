package wire

import (
	"encoding/json"
	"fmt"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkApplyMessageBatch(b *testing.B) {
	const history = 4096
	source := newShellSnapshotFixture(1, history, 32)
	list := source.Messages["s_00"]
	for _, count := range []int{1, 32} {
		b.Run(fmt.Sprintf("messages=%d", count), func(b *testing.B) {
			patch := PatchSet{Revision: source.Revision + 1}
			for _, message := range list[history-count:] {
				message.Blocks = []contracts.Block{{Kind: "text", Text: "revised"}}
				body, err := json.Marshal(message)
				if err != nil {
					b.Fatal(err)
				}
				patch.Ops = append(patch.Ops, PatchOp{
					Domain: contracts.DomainMessages, Op: PatchOpUpsertMessage,
					SessionID: message.SessionID, ID: message.ID, Value: body,
				})
			}
			for b.Loop() {
				target := source
				if applied, err := ApplyPatch(&target, patch); !applied || err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
