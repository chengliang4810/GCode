package engine

import (
	"context"
	"errors"
	sessions "gcode/internal/session"
	sessionstore "gcode/internal/session/store"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
)

func TestStreamTextRetainsSnapshotsAndResetsAfterRetry(t *testing.T) {
	core := &Engine{background: t.Context(),
		state: contracts.Snapshot{Messages: map[string][]contracts.Message{}},
		runs:  map[string]*sessions.Execution{"session": {ID: "run"}},
	}
	apply := func(event agent.Event) {
		t.Helper()
		if err := core.applyAgentEvent("session", "run", event); err != nil {
			t.Fatal(err)
		}
	}
	apply(agent.MessageStarted{})
	apply(agent.MessageDelta{Text: "first"})
	first := core.snapshotLocked("session")
	apply(agent.MessageDelta{Text: " second", Reasoning: "thinking"})
	second := core.snapshotLocked("session")
	apply(agent.MessageRetry{})
	apply(agent.MessageDelta{Text: "retry"})
	if first.Messages["session"][0].Blocks[0].Text != "first" ||
		second.Messages["session"][0].Blocks[0].Text != "first second" ||
		core.state.Messages["session"][0].Blocks[0].Text != "retry" {
		t.Fatal("stream growth or retry changed published snapshots")
	}
}

func TestPublishedSnapshotsRetainIndependentSubscriberOwnership(t *testing.T) {
	core := &Engine{background: t.Context(),
		journal: sessionstore.Repository{Transcripts: sessions.Transcripts{"session": {}}},
		state: contracts.Snapshot{
			Sessions: []contracts.Session{{ID: "session", Title: "original"}},
			Messages: map[string][]contracts.Message{"session": {{ID: "message", Blocks: []contracts.Block{{Kind: "text", Text: "original"}}}}},
		},
	}
	a := observeState(t, core, "session")
	b := observeState(t, core, "session")
	<-a
	<-b
	core.publishLocked(contracts.Event{Kind: "state.changed"})
	first, second := <-a, <-b
	first.Snapshot.Sessions[0].Title = "changed"
	first.Snapshot.Messages["session"][0].Blocks[0].Text = "changed"
	if second.Snapshot.Sessions[0].Title != "original" ||
		second.Snapshot.Messages["session"][0].Blocks[0].Text != "original" ||
		core.state.Sessions[0].Title != "original" ||
		core.state.Messages["session"][0].Blocks[0].Text != "original" {
		t.Fatal("subscriber modified another subscriber or the engine")
	}
}

func TestUnchangedIndexAvoidsReplacementButRepairsMissingFile(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	t.Cleanup(func() { _ = core.Close() })
	core.mu.Lock()
	defer core.mu.Unlock()
	if err := core.persistLocked(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(core.storage.ConfigDirectory(), "engine.json")
	anchor := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, anchor, anchor); err != nil {
		t.Fatal(err)
	}
	if err := core.persistLocked(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || !info.ModTime().Equal(anchor) {
		t.Fatalf("unchanged index was replaced: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := core.persistLocked(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("missing index was not repaired:", err)
	}
}

func TestWaitingTerminalCommandDoesNotBlockSnapshots(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateTerminal(t.Context(), contracts.CreateTerminal{}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	id := core.state.Terminals[0].ID
	host := core.terminals[id]
	core.mu.Unlock()
	started, release := make(chan struct{}), make(chan struct{})
	owner := make(chan error, 1)
	go func() {
		owner <- host.Execute(t.Context(), contracts.UpdateTerminal{Action: contracts.TerminalResize, ID: id, TerminalSize: &contracts.TerminalSize{Columns: 95, Rows: 24}}, func() error {
			close(started)
			<-release
			return nil
		})
	}()
	select {
	case <-started:
	case err := <-owner:
		t.Fatalf("terminal exited early: %v", err)
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("resize never started")
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- core.UpdateTerminal(ctx, contracts.UpdateTerminal{Action: contracts.TerminalWrite, ID: id, Text: "input"})
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("waiting terminal command: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("cancelled operation blocked behind resize")
		}
		close(release)
		if err := <-owner; err != nil {
			t.Error(err)
		}
	}()
	for range 20 {
		snapshot := make(chan error, 1)
		go func() { _, err := core.Snapshot(t.Context()); snapshot <- err }()
		select {
		case err := <-snapshot:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("waiting on a terminal holds the engine mutex")
		}
	}
}

func observeState(t *testing.T, core *Engine, ids ...string) <-chan contracts.Event {
	t.Helper()
	ch, err := core.Subscribe(t.Context(), ids...)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}
