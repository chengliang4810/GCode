package host

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	sessionstore "gcode/internal/session/store"
	"gcode/internal/storage"
)

func BenchmarkSnapshotDuringPersistenceIO(b *testing.B) {
	core := benchmarkSessionPersistenceCore(b, 1)
	core.mu.Lock()
	core.state.Messages[core.state.Sessions[0].ID] = []contracts.Message{{
		ID: "large-message", Blocks: []contracts.Block{{Kind: "text", Text: strings.Repeat("x", 512<<10)}},
	}}
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	core.mu.Unlock()
	go func() {
		core.mu.Lock()
		defer core.mu.Unlock()
		done <- core.holdPersistenceLocked(core.state.Sessions[0].ID, true, started, release)
	}()
	<-started
	b.Cleanup(func() {
		close(release)
		if err := <-done; err != nil {
			b.Fatal(err)
		}
	})
	b.ReportAllocs()
	for b.Loop() {
		if _, err := core.Snapshot(context.Background(), core.state.Sessions[0].ID); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPersistSessionIndex(b *testing.B) {
	for _, count := range []int{10, 1000, 10000, 30000} {
		b.Run(fmt.Sprintf("N%d", count), func(b *testing.B) {
			store, err := storage.Open(storage.Options{Home: b.TempDir()})
			if err != nil {
				b.Fatal(err)
			}
			core, err := Open(Options{Storage: store})
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				if err := core.Close(); err != nil {
					b.Error(err)
				}
			})
			if err := core.CreateSession(b.Context(), contracts.CreateSession{Name: "Baseline session"}); err != nil {
				b.Fatal(err)
			}

			// Only the edited session needs a journal. The others stay unloaded.
			core.mu.Lock()
			first := core.state.Sessions[0]
			for i := 1; i < count; i++ {
				s := first
				s.ID = fmt.Sprintf("%012x", uint64(i)*0x1e3779b1)
				s.Title = "Baseline session " + s.ID
				s.CWD = filepath.Join(filepath.Dir(first.CWD), s.ID)
				core.state.Sessions = append(core.state.Sessions, s)
				core.journal.Records[s.ID] = core.journal.Records[first.ID]
			}
			err = core.persistLocked()
			core.mu.Unlock()
			if err != nil {
				b.Fatal(err)
			}
			path := filepath.Join(store.ConfigDirectory(), storage.IndexFile)
			b.Run("Unchanged", func(b *testing.B) {
				before, err := os.Stat(path)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					core.mu.Lock()
					err := core.persistLocked()
					core.mu.Unlock()
					if err != nil {
						b.Fatal(err)
					}
				}
				if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
					b.Fatalf("unchanged index replaced or missing: %v", err)
				}
			})
			iteration := 0
			b.Run("Rename", func(b *testing.B) {
				b.ReportAllocs()
				var title string
				for b.Loop() {
					iteration++
					title = fmt.Sprintf("rename-%d", iteration)
					if err := core.UpdateSession(b.Context(), contracts.UpdateSession{ID: first.ID, Title: &title}); err != nil {
						b.Fatal(err)
					}
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					b.Fatal(err)
				}
				var index sessionstore.Index
				if err := json.Unmarshal(raw, &index); err != nil {
					b.Fatal(err)
				}
				if len(index.Records) != count || len(index.Snapshot.Sessions) != count || index.Snapshot.Sessions[0].Title != title {
					b.Fatal("persisted session index does not match rename")
				}
			})
		})
	}
}
