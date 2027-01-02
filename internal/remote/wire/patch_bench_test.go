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

func BenchmarkApplyFilePatch(b *testing.B) {
	source := contracts.Snapshot{Files: make([]contracts.File, 1024)}
	for i := range source.Files {
		name := fmt.Sprintf("src/file%d.go", i)
		source.Files[i] = contracts.File{ID: name, Path: name, Version: 1}
	}
	file := source.Files[len(source.Files)-1]
	file.Version++
	file.Loaded = true
	file.Content = "package main"
	value, err := json.Marshal(file)
	if err != nil {
		b.Fatal(err)
	}
	patch := PatchSet{Revision: 1, Ops: []PatchOp{{
		Domain: contracts.DomainFiles, Op: PatchOpUpsert, ID: file.ID, Value: value,
	}}}
	b.ReportAllocs()
	for b.Loop() {
		target := source
		if applied, err := ApplyPatch(&target, patch); !applied || err != nil || target.Files[len(target.Files)-1] != file {
			b.Fatal("file patch failed", err)
		}
	}
}
