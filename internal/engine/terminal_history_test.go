package engine

import (
	"context"
	"errors"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/testenv"
)

func TestExitedTerminalReopensReadOnlyAcrossRestart(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	defer core.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	events, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.CreateTerminal(ctx, contracts.CreateTerminal{}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Terminals) != 1 {
		t.Fatalf("terminal: %v", err)
	}
	id := state.Terminals[0].ID
	stream, err := core.OpenTerminal(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if err := testenv.AwaitShell(ctx, stream); err != nil {
		t.Fatal(err)
	}
	cmd := "printf '%s%s\\n' history- verified; exit 0\r"
	if runtime.GOOS == "windows" {
		cmd = "Write-Output ('history-' + 'verified'); exit 0\r"
	}
	if _, err := stream.Write([]byte(cmd)); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("stream closed before exit")
			}
			if event.Kind == contracts.EventTerminalExited {
				goto finished
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
finished:
	read := func(host *Engine) string {
		t.Helper()
		snapshot, err := host.Snapshot(ctx)
		if err != nil || len(snapshot.Terminals) != 1 || snapshot.Terminals[0].Status != "exited" {
			t.Fatalf("exit metadata: %+v %v", snapshot.Terminals, err)
		}
		host.mu.Lock()
		active := len(host.terminals)
		host.mu.Unlock()
		if active != 0 {
			t.Fatal("exited process still reserves a terminal slot")
		}
		history, err := host.OpenTerminal(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		defer history.Close()
		data, err := io.ReadAll(history)
		if err != nil || !strings.Contains(string(data), "history-verified") {
			t.Fatalf("missing history from %d bytes: %v", len(data), err)
		}
		if _, err := history.Write([]byte("exit\r")); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("history accepted input: %v", err)
		}
		return string(data)
	}
	before := read(core)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	next := openStorageTestCore(t, home)
	defer next.Close()
	if read(next) != before {
		t.Fatal("terminal history changed on restart")
	}
	if err := next.CloseTerminal(ctx, contracts.CloseTerminal{ID: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := next.OpenTerminal(ctx, id); err == nil {
		t.Fatal("closed terminal can still be opened")
	}
}

func TestSessionDeleteRemovesOnlyItsTerminals(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := state.Sessions[0].ID
	events, err := core.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{id, ""} {
		if err := core.CreateTerminal(ctx, contracts.CreateTerminal{SessionID: owner}); err != nil {
			t.Fatal(err)
		}
	}
	state, err = core.Snapshot(ctx, id)
	if err != nil || len(state.Terminals) != 2 {
		t.Fatalf("initial terminals: %v %v", len(state.Terminals), err)
	}
	var owned, other string
	for _, m := range state.Terminals {
		if m.SessionID == id {
			owned = m.ID
		} else {
			other = m.ID
		}
	}
	restore := blockSessionIndex(t, core)
	defer restore()
	if err = core.DeleteSession(ctx, contracts.DeleteSession{ID: id}); err == nil {
		t.Fatal("deletion with blocked index succeeded")
	}
	restore()
	stream, err := core.OpenTerminal(ctx, owned)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if err = testenv.AwaitShell(ctx, stream); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	sessionTerminal := core.terminals[owned]
	core.mu.Unlock()
	if err = core.DeleteSession(ctx, contracts.DeleteSession{ID: id}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	core.mu.Lock()
	unrelated := core.terminals[other] != nil
	leak := core.terminals[owned] != nil || len(core.state.Terminals) != 1
	core.mu.Unlock()
	if leak || !unrelated {
		t.Fatalf("after delete retained conversation terminal=%v, kept independent terminal=%v", leak, unrelated)
	}
	ended := make(chan struct{})
	go func() { _, _ = sessionTerminal.Result(); close(ended) }()
	select {
	case <-ctx.Done():
		t.Fatal("orphaned terminal process")
	case <-ended:
	}
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("subscriber disconnected")
			}
			if event.Kind != contracts.EventSessionDeleted {
				continue
			}
			if event.Update == nil || !event.Update.Replaces(contracts.DomainTerminals) {
				t.Fatal("terminal list not updated")
			}
			return
		case <-ctx.Done():
			t.Fatal("missing delete event")
		}
	}
}
