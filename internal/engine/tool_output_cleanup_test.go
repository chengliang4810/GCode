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
	path, err := core.storeToolOutput(t.Context(), source, "shared output")
	if err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	if err := core.ensureSessionDataLocked(source.ID); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.transcripts[source.ID].History = []model.Message{{Role: "tool", OutputFile: path}}
	core.transcripts[source.ID].Context = model.CloneMessages(core.transcripts[source.ID].History)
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
	path, err := core.storeToolOutput(t.Context(), session, "owned output")
	if err != nil {
		t.Fatal(err)
	}
	stream, streamPath, err := core.openToolOutput(session)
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
