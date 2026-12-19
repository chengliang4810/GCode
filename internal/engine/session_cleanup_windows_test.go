package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
)

func TestSessionCleanupRetriesLockedHookTranscript(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	for range 2 {
		if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create"}); err != nil {
			t.Fatal(err)
		}
	}
	core.mu.Lock()
	target, survivor := core.state.Sessions[0].ID, core.state.Sessions[1].ID
	core.mu.Unlock()
	path := filepath.Join(core.storage.Directory(), "sessions", target, "hook-transcript.jsonl")
	data := fmt.Appendf(nil, `{"sessionId":%q,"uuid":%q}`, target, target+"-0")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	// On Windows, an ordinary file reader prevents deletion until it closes.
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.delete", ID: target}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	core.mu.Lock()
	_, pending := core.pendingSessionCleanup[target]
	core.mu.Unlock()
	if !pending {
		t.Fatal("cleanup forgot the locked transcript")
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.storage.retry", SessionID: survivor}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("transcript not removed on retry: %v", err)
	}
	core.mu.Lock()
	_, pending = core.pendingSessionCleanup[target]
	core.mu.Unlock()
	if pending {
		t.Fatal("cleanup remained pending after transcript was removed")
	}
}
