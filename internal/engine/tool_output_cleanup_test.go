package engine

import (
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestToolOutputCleanupKeepsForkReferenceUntilLastHistoryIsDeleted(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	source := core.state.Sessions[0]
	path, err := core.journal.StoreOutput(t.Context(), source, "shared output")
	if err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	if err := core.journal.EnsureLoaded(source.ID); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.journal.Transcripts[source.ID].History = []model.Message{{Role: "tool", OutputFile: path}}
	core.journal.Transcripts[source.ID].Context = model.CloneMessages(core.journal.Transcripts[source.ID].History)
	err = core.persistLocked(source.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.ForkSession(t.Context(), contracts.ForkSession{Action: contracts.ForkBranch, SessionID: source.ID, Name: "fork"}); err != nil {
		t.Fatal(err)
	}
	fork := core.state.Sessions[0]
	if fork.ID == source.ID {
		t.Fatal("fork not created")
	}
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: source.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if data, err := os.ReadFile(path); err != nil || string(data) != "shared output" {
		t.Fatalf("source deletion removed fork output: %q %v", data, err)
	}
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: fork.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("last history deletion retained shared output: %v", err)
	}
}

func TestToolOutputCleanupRemovesOwnedOutputsAndKeepsUnknownFiles(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	path, err := core.journal.StoreOutput(t.Context(), session, "owned output")
	if err != nil {
		t.Fatal(err)
	}
	stream, streamPath, err := core.journal.OpenOutput(session)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Write([]byte("owned stream")); err != nil {
		t.Fatal(err)
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	unknown := filepath.Join(filepath.Dir(path), "user-notes.txt")
	if err := os.WriteFile(unknown, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: session.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	for _, removed := range []string{path, streamPath} {
		if _, err := os.Stat(removed); !os.IsNotExist(err) {
			t.Fatalf("owned output retained %s: %v", removed, err)
		}
	}
	if data, err := os.ReadFile(unknown); err != nil || string(data) != "keep" {
		t.Fatal("unknown file was removed")
	}
}

func TestToolOutputCleanupRetriesUnreadableDirectoryAfterRestart(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	defer func() { _ = core.Close() }()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	path, err := core.journal.StoreOutput(t.Context(), session, "retained until the data directory returns")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Dir(path)
	if err = os.Rename(folder, folder+".offline"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(folder, []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = core.DeleteSession(t.Context(), contracts.DeleteSession{ID: session.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	core.mu.Lock()
	_, pending := core.journal.PendingCleanup[session.ID]
	core.mu.Unlock()
	if !pending {
		t.Fatal("lost cleanup record")
	}
	if err = core.Close(); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(folder); err != nil || string(content) != "occupied" {
		t.Fatal("unrelated file was modified", err)
	}
	if err = os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(folder+".offline", folder); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	waitSessionCleanup(t, core)
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("output still present", err)
	}
	core.mu.Lock()
	_, pending = core.journal.PendingCleanup[session.ID]
	core.mu.Unlock()
	if pending {
		t.Fatal("cleanup did not settle")
	}
}
