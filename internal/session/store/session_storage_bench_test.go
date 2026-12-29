package store

import (
	"fmt"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func BenchmarkLoadSharedRoot(b *testing.B) {
	for _, count := range []int{1, 100, 10000} {
		b.Run(fmt.Sprintf("sessions=%d", count), func(b *testing.B) {
			roots, err := storage.Open(storage.Options{Home: b.TempDir()})
			if err != nil {
				b.Fatal(err)
			}
			defer roots.Close()
			state := contracts.Snapshot{Messages: make(map[string][]contracts.Message)}
			writer := New(roots, &state)
			first, err := writer.Create(contracts.CreateSession{Name: "Conversation"}, "")
			if err != nil {
				b.Fatal(err)
			}
			if err := writer.Commit(); err != nil {
				b.Fatal(err)
			}
			// Load reads only the index. Reuse a committed cursor for the extra headers.
			for i := 1; i < count; i++ {
				s := first
				s.ID = fmt.Sprintf("%012x", i)
				s.CWD = filepath.Join(filepath.Dir(first.CWD), s.ID)
				state.Sessions = append(state.Sessions, s)
				writer.Records[s.ID] = writer.Records[first.ID]
			}
			if err := writer.Commit(); err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			for b.Loop() {
				var snapshot contracts.Snapshot
				reader := New(roots, &snapshot)
				if err := reader.Load(); err != nil {
					b.Fatal(err)
				}
				if len(snapshot.Sessions) != count || snapshot.Sessions[count-1].StorageError != "" {
					b.Fatal("failed to restore shared-root sessions")
				}
			}
		})
	}
}
