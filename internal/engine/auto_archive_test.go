package engine

import (
	"gcode/internal/storage"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestAutoArchiveSettingsAndRestore(t *testing.T) {
	home := t.TempDir()
	core := openRetentionHost(t, home)
	ctx := t.Context()
	core.mu.Lock()

	old := newTestSession(t, core, "", "Old")
	pinned := newTestSession(t, core, "", "Pinned")
	recent := newTestSession(t, core, "", "Recent")
	active := newTestSession(t, core, "", "Active")
	unread := newTestSession(t, core, "", "Unread")
	cutoff := time.Now().Add(-4 * 24 * time.Hour)
	for _, id := range []string{old.ID, pinned.ID, active.ID, unread.ID} {
		core.state.Sessions[core.state.SessionIndex(id)].UpdatedAt = cutoff
	}
	core.state.Sessions[core.state.SessionIndex(pinned.ID)].Pinned = true
	core.state.Sessions[core.state.SessionIndex(unread.ID)].Unread = true
	core.state.Queue = append(core.state.Queue, contracts.QueuedMessage{SessionID: active.ID})
	if err := core.persistLocked(); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.mu.Unlock()

	assertArchived := func(core *Engine, wantOld, wantRecent bool) contracts.Snapshot {
		t.Helper()
		snapshot, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{old.ID: wantOld, pinned.ID: false, recent.ID: wantRecent, active.ID: false, unread.ID: false}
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
	settings := assertArchived(core, false, false).Settings
	settings.General.AutoArchiveAfter = "3d"
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	assertArchived(core, true, false)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openRetentionHost(t, home)
	if got := assertArchived(reopened, true, false).Settings.General.AutoArchiveAfter; got != "3d" {
		t.Fatalf("reopened auto-archive interval = %q", got)
	}
	restoredAt := time.Now()
	if err := reopened.ArchiveSession(ctx, contracts.ArchiveSession{ID: old.ID}); err != nil {
		t.Fatal(err)
	}
	reopened.scanAutoArchive(restoredAt.Add(2 * 24 * time.Hour))
	restored := assertArchived(reopened, false, false)
	session := restored.Sessions[restored.SessionIndex(old.ID)]
	if session.UpdatedAt.Before(restoredAt) || !session.ArchivedAt.IsZero() {
		t.Fatalf("restored: %+v", session)
	}
	reopened.scanAutoArchive(restoredAt.Add(4 * 24 * time.Hour))
	assertArchived(reopened, true, true)
}

func TestAutoArchiveRunsOnHostStartup(t *testing.T) {
	home := t.TempDir()
	core := openRetentionHost(t, home)
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings := snapshot.Settings
	settings.General.AutoArchiveAfter = "7d"
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	session := newTestSession(t, core, "", "Inactive")
	core.state.Sessions[core.state.SessionIndex(session.ID)].UpdatedAt = time.Now().Add(-8 * 24 * time.Hour)
	err = core.persistLocked(session.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openRetentionHost(t, home)
	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshot, err := reopened.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Sessions) == 1 && snapshot.Sessions[0].Archived && !snapshot.Sessions[0].ArchivedAt.IsZero() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("host startup did not archive inactive conversation: %+v", snapshot.Sessions)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAutoArchivePurgePreservesPinnedForkAssets(t *testing.T) {
	home := t.TempDir()
	core := openRetentionHost(t, home)
	now := time.Now().UTC().Truncate(time.Second)
	item := importCleanupAttachment(t, core)
	attachment := filepath.Join(core.storage.Directory(), "uploads", item.ID)
	core.mu.Lock()
	source := newTestSession(t, core, "", "Source")
	core.mu.Unlock()
	output, err := core.journal.StoreOutput(t.Context(), source, "shared output")
	if err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	core.state.Messages[source.ID] = []contracts.Message{{ID: "first", SessionID: source.ID, Role: "user", Blocks: []contracts.Block{{Kind: "attachment", Attachment: &item}}}}
	core.journal.Transcripts[source.ID].History = []model.Message{{Role: "tool", OutputFile: output}}
	core.journal.Transcripts[source.ID].Context = model.CloneMessages(core.journal.Transcripts[source.ID].History)
	err = core.persistLocked(source.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.ForkSession(t.Context(), contracts.ForkSession{Action: contracts.ForkBranch, SessionID: source.ID, Name: "Fork"}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	fork := core.state.Sessions[0].ID
	for i := range core.state.Sessions {
		row := &core.state.Sessions[i]
		if err := core.journal.EnsureLoaded(row.ID); err != nil {
			core.mu.Unlock()
			t.Fatal(err)
		}
		row.UpdatedAt = now.Add(-30 * 24 * time.Hour)
		row.SetArchived(true, now)
		if row.ID == fork {
			row.Pinned = true
		}
	}
	err = core.persistLocked(source.ID, fork)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openRetentionHost(t, home)
	check := func(expected int) {
		t.Helper()
		waitSessionCleanup(t, core)
		state, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(state.Sessions) != expected {
			t.Fatalf("expected %d sessions: %+v", expected, state.Sessions)
		}
		if expected == 1 && (state.Sessions[0].ID != fork || !state.Sessions[0].Pinned) {
			t.Fatalf("pinned session was deleted: %+v", state.Sessions)
		}
		for _, file := range []string{output, attachment} {
			_, err := os.Stat(file)
			if expected > 0 && err != nil || expected == 0 && !os.IsNotExist(err) {
				t.Fatalf("asset %s with %d sessions: %v", file, expected, err)
			}
		}
	}
	core.scanAutoArchive(now.Add(90 * 24 * time.Hour))
	check(2)
	core.mu.Lock()
	core.state.Settings.General.AutoDeleteAfter = "7d"
	core.mu.Unlock()
	core.scanAutoArchive(now.Add(7*24*time.Hour - time.Second))
	check(2)
	core.scanAutoArchive(now.Add(7 * 24 * time.Hour))
	check(1)
	core.mu.Lock()
	if err := core.journal.EnsureLoaded(fork); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.state.Sessions[0].Pinned = false
	err = core.persistLocked(fork)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	core.scanAutoArchive(now.Add(8 * 24 * time.Hour))
	check(0)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openRetentionHost(t, home)
	check(0)
}

func TestAutoArchiveFollowsSideChatActivityAndPin(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	core := openRetentionHost(t, t.TempDir())
	core.mu.Lock()
	parent := newTestSession(t, core, "", "Parent")
	child := newTestSession(t, core, "", "Side chat")
	core.state.Sessions[core.state.SessionIndex(parent.ID)].UpdatedAt = now.Add(-30 * 24 * time.Hour)
	side := &core.state.Sessions[core.state.SessionIndex(child.ID)]
	side.ParentSessionID = parent.ID
	side.SideChat = true
	side.UpdatedAt = now
	core.state.Settings.General.AutoArchiveAfter = "2d"
	core.state.Settings.General.AutoDeleteAfter = "1d"
	err := core.persistLocked(parent.ID, child.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	check := func(archived bool, remain int) {
		t.Helper()
		core.mu.Lock()
		defer core.mu.Unlock()
		if len(core.state.Sessions) != remain || remain > 0 && core.state.Sessions[core.state.SessionIndex(parent.ID)].Archived != archived {
			t.Fatalf("unexpected archive: %+v", core.state.Sessions)
		}
	}
	core.scanAutoArchive(now)
	check(false, 2)
	core.scanAutoArchive(now.Add(48 * time.Hour))
	check(true, 2)
	for _, pinned := range []bool{true, false} {
		core.mu.Lock()
		if err := core.journal.EnsureLoaded(child.ID); err != nil {
			core.mu.Unlock()
			t.Fatal(err)
		}
		core.state.Sessions[core.state.SessionIndex(child.ID)].Pinned = pinned
		err = core.persistLocked(child.ID)
		core.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		core.scanAutoArchive(now.Add(72 * time.Hour))
		if pinned {
			check(true, 2)
		} else {
			check(false, 0)
		}
	}
}

func TestArchivedConversationRestoresOnAcceptedInput(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done.", nil, true)
	}))
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := state.Sessions[0].ID
	if err = core.ArchiveSession(ctx, contracts.ArchiveSession{ID: id, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	send := contracts.SendMessage{SessionID: id, ModelID: "unavailable/missing", Text: "Continue"}
	if err = core.SendMessage(ctx, send); err == nil {
		t.Fatal("accepted unavailable model")
	}
	state, err = core.Snapshot(ctx, id)
	if err != nil || !state.Sessions[0].Archived || state.Sessions[0].ArchivedAt.IsZero() {
		t.Fatal("failed input restored the archive")
	}
	send.ModelID = "goal/model"
	if err = core.SendMessage(ctx, send); err != nil {
		t.Fatal(err)
	}
	state = waitRunSettled(t, core, id)
	if s := state.Sessions[0]; s.Archived || !s.ArchivedAt.IsZero() || s.LastOutcome != "completed" {
		t.Fatalf("after send archived=%t since=%v outcome=%s", s.Archived, s.ArchivedAt, s.LastOutcome)
	}
}

func TestAutoArchiveRetainsUnavailableFamilyAndPurgesOtherRoots(t *testing.T) {
	core := openRetentionHost(t, t.TempDir())
	now := time.Now().UTC()
	earlier := now.Add(-72 * time.Hour)
	core.mu.Lock()
	ids := make([]string, 4)
	for i, name := range []string{"Parent", "Side", "Child", "Independent"} {
		item := newTestSession(t, core, "", name)
		ids[i] = item.ID
		record := &core.state.Sessions[core.state.SessionIndex(item.ID)]
		record.UpdatedAt = earlier
		switch i {
		case 1, 2:
			record.ParentSessionID = ids[i-1]
			record.SideChat = true
		default:
			record.SetArchived(true, earlier)
		}
	}
	err := core.persistLocked(ids...)
	core.evictIdleSessionsLocked()
	core.state.Settings.General.AutoDeleteAfter = "2d"
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(core.storage.Directory(), "sessions", ids[2], storage.SessionJournal)
	if err = os.Rename(path, path+".offline"); err != nil {
		t.Fatal(err)
	}
	core.scanAutoArchive(now)
	waitSessionCleanup(t, core)
	view, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Sessions) != 3 || view.SessionIndex(ids[3]) >= 0 || view.SessionIndex(ids[2]) < 0 {
		t.Fatalf("expected the whole unavailable family to remain: %d", len(view.Sessions))
	}
	if err = os.Rename(path+".offline", path); err != nil {
		t.Fatal(err)
	}
	core.scanAutoArchive(now)
	waitSessionCleanup(t, core)
	view, err = core.Snapshot(t.Context())
	if err != nil || len(view.Sessions) != 0 {
		t.Fatalf("remaining after storage recovery: %d, %v", len(view.Sessions), err)
	}
}
