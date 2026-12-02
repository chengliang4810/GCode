package engine

import (
	"context"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func TestAutoArchiveSettingsAndRestore(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = core.Close() })
	ctx := t.Context()
	core.mu.Lock()
	core.localDesktop = true
	old := newTestSession(t, core, "", "Old")
	pinned := newTestSession(t, core, "", "Pinned")
	recent := newTestSession(t, core, "", "Recent")
	active := newTestSession(t, core, "", "Active")
	unread := newTestSession(t, core, "", "Unread")
	cutoff := time.Now().Add(-4 * 24 * time.Hour)
	for _, id := range []string{old.ID, pinned.ID, active.ID, unread.ID} {
		core.state.Sessions[core.sessionIndex(id)].UpdatedAt = cutoff
	}
	core.state.Sessions[core.sessionIndex(pinned.ID)].Pinned = true
	core.state.Sessions[core.sessionIndex(unread.ID)].Unread = true
	core.state.Queue = append(core.state.Queue, contracts.QueuedMessage{SessionID: active.ID})
	if err := core.persistLocked(); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.mu.Unlock()

	assertArchived := func(core *Engine, wantOld bool) contracts.Snapshot {
		t.Helper()
		snapshot, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{old.ID: wantOld, pinned.ID: false, recent.ID: false, active.ID: false, unread.ID: false}
		for _, session := range snapshot.Sessions {
			if session.Archived != want[session.ID] {
				t.Errorf("%s archived = %t, want %t", session.Title, session.Archived, want[session.ID])
			}
			delete(want, session.ID)
		}
		if len(want) != 0 {
			t.Fatalf("missing sessions: %v", want)
		}
		return snapshot
	}

	core.scanAutoArchive(time.Now())
	settings := assertArchived(core, false).Settings
	settings.General.AutoArchiveAfter = "3d"
	if err := core.Execute(ctx, contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	assertArchived(core, true)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = reopened.Close() })
	if got := assertArchived(reopened, true).Settings.General.AutoArchiveAfter; got != "3d" {
		t.Fatalf("reopened auto-archive interval = %q", got)
	}
	reopened.mu.Lock()
	reopened.localDesktop = true
	reopened.mu.Unlock()
	if err := reopened.Execute(ctx, contracts.Command{Kind: "session.archive", ID: old.ID}); err != nil {
		t.Fatal(err)
	}
	reopened.scanAutoArchive(time.Now())
	assertArchived(reopened, false)
}

func TestAutoArchiveRunsOnLocalStartup(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = core.Close() })
	core.mu.Lock()
	session := newTestSession(t, core, "", "Inactive")
	core.state.Sessions[core.sessionIndex(session.ID)].UpdatedAt = time.Now().Add(-8 * 24 * time.Hour)
	core.mu.Unlock()
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings := snapshot.Settings
	settings.General.AutoArchiveAfter = "7d"
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	snapshot, err = core.Snapshot(t.Context())
	if err != nil || snapshot.Sessions[0].Archived {
		t.Fatalf("headless host changed the archive state: %v", err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	local, err := Open(Options{Storage: store, LocalDesktop: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	events, err := local.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var snapshotView contracts.Snapshot
	for event := range events {
		if event.Snapshot != nil {
			snapshotView = *event.Snapshot
		} else if event.Patch != nil {
			if _, err := contracts.ApplyPatch(&snapshotView, *event.Patch); err != nil {
				t.Fatal(err)
			}
		}
		if len(snapshotView.Sessions) > 0 && snapshotView.Sessions[0].Archived {
			return
		}
	}
	t.Fatal("local startup did not archive the inactive conversation")
}
