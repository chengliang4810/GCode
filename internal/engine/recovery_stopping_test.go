package engine

import (
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestRestartSettlesPersistedStoppingRun(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	core.mu.Lock()
	session := newTestSession(t, core, "", "stopping")
	core.mu.Unlock()
	storeTestMessage(t, core, session.ID, "hello")
	core.mu.Lock()
	core.state.Runs = append(core.state.Runs, contracts.Run{
		ID: "run", SessionID: session.ID, Status: contracts.RunStatusStopping,
		FinishReason: contracts.FinishReasonUserStop, StartedAt: time.Now(),
	})
	err := core.persistLocked(session.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = core.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openStorageTestCore(t, home)
	defer reopened.Close()
	// The index restores without loading any conversation body.
	restored := runByID(reopened.state.Runs, "run")
	if restored == nil || restored.Status != contracts.RunStatusInterrupted || restored.FinishReason != "engineRestarted" {
		t.Fatalf("persisted stopping run was not settled on restart: %+v", reopened.state.Runs)
	}
	// Loading the conversation replays the session record, which still holds
	// the transient status and must be settled again.
	if _, err = reopened.Snapshot(t.Context(), session.ID); err != nil {
		t.Fatal(err)
	}
	loaded := runByID(reopened.state.Runs, "run")
	if loaded == nil || loaded.Status != contracts.RunStatusInterrupted || loaded.FinishReason != "engineRestarted" {
		t.Fatalf("loaded stopping run was not settled by session recovery: %+v", reopened.state.Runs)
	}
}

func runByID(runs []contracts.Run, id string) *contracts.Run {
	for i := range runs {
		if runs[i].ID == id {
			return &runs[i]
		}
	}
	return nil
}
