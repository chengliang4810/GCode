package engine

import (
	"errors"
	"gcode/internal/contracts"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionCleanupRetriesOfflineUploadAfterForkDeletion(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = core.Close() })
	submit := func(c contracts.Command) {
		t.Helper()
		if err := core.Execute(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	item := importCleanupAttachment(t, core)
	original := core.storage.Directory()
	submit(contracts.Command{Kind: "session.create", Name: "Original"})
	id := core.state.Sessions[0].ID
	core.mu.Lock()
	err := core.ensureSessionDataLocked(id)
	if err == nil {
		core.state.Messages[id] = []contracts.Message{{ID: "attached", Role: "user", SessionID: id, Blocks: []contracts.Block{{Kind: "attachment", Attachment: &item}}}}
		err = core.persistLocked(id)
	}
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	submit(contracts.Command{Kind: "storage.change", Path: filepath.Join(home, "new-root")})
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	submit(contracts.Command{Kind: "session.branch", SessionID: id, Name: "Using original upload"})
	fork := core.state.Sessions[0]
	if fork.StorageRootID == item.StorageRootID {
		t.Fatal("expected a cross-root branch")
	}
	submit(contracts.Command{Kind: "session.delete", ID: id})
	waitSessionCleanup(t, core)
	path := filepath.Join(original, "uploads", item.ID)
	if _, err := os.Stat(path); err != nil {
		t.Fatal("shared upload removed too early", err)
	}
	marker := filepath.Join(original, ".gcode-root.json")
	if err := os.Rename(marker, marker+".offline"); err != nil {
		t.Fatal(err)
	}
	submit(contracts.Command{Kind: "session.delete", ID: fork.ID})
	waitSessionCleanup(t, core)
	core.mu.Lock()
	pending := core.pendingSessionCleanup[fork.ID].Attachments[item.ID]
	core.mu.Unlock()
	if pending != item.StorageRootID {
		t.Fatal("cleanup lost ownership of the offline upload")
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(marker+".offline", marker); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	waitSessionCleanup(t, core)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("orphaned upload after restart", err)
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	if len(core.state.Attachments) != 0 || len(core.pendingSessionCleanup) != 0 {
		t.Fatal("completed upload cleanup was not settled")
	}
}
