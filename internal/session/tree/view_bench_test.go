package tree_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/store"
	"gcode/internal/storage"
)

func BenchmarkSessionTree(b *testing.B) {
	for _, c := range []struct{ kib, saves int }{{1, 1}, {256, 1}, {256, 64}, {256, 256}, {1024, 128}} {
		b.Run(fmt.Sprintf("K%d-S%d", c.kib, c.saves), func(b *testing.B) {
			db, err := storage.Open(storage.Options{Home: b.TempDir()})
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() { db.Close() })
			repo := store.New(db, &contracts.Snapshot{})
			s := contracts.Session{ID: "000000000001", StorageRootID: db.ActiveRootID()}
			if err := os.MkdirAll(filepath.Join(db.Directory(), "sessions", s.ID), 0700); err != nil {
				b.Fatal(err)
			}
			disk := store.Record{Session: s, SessionID: s.ID, RootID: s.StorageRootID}
			disk.Messages = []contracts.Message{{ID: "last", SessionID: s.ID, Role: "assistant", Blocks: []contracts.Block{{Kind: "text"}}}}
			text := strings.Repeat("abcdefghijklmno ", 64*c.kib)
			var cursor string
			var refs store.ImageRefs
			for i := 1; i <= c.saves; i++ {
				disk.Messages[0].Blocks[0].Text = text[:len(text)*i/c.saves]
				if i == c.saves {
					disk.History = []model.Message{{Role: "assistant", Text: text, ReplyID: "last"}}
					disk.Context = model.CloneMessages(disk.History)
				}
				cursor, err = repo.AppendJournal(disk, cursor, &refs)
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				v, err := repo.Tree(b.Context(), s, cursor)
				if err != nil || v.LeafID != "last" || len(v.Nodes) != 1 || v.Nodes[0].Text != text[:120]+"…" {
					b.Fatalf("tree = %+v, err = %v", v, err)
				}
			}
		})
	}
}
