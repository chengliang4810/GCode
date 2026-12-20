package engine

import (
	"bytes"
	"context"
	"encoding/json"
	sessionstore "gcode/internal/session/store"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func newTestSession(t *testing.T, core *Engine, projectID, title string) contracts.Session {
	t.Helper()
	session, err := core.journal.Create(contracts.CreateSession{ProjectID: projectID, Name: title}, "")
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func openStorageTestCore(t *testing.T, home string) *Engine {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	return core
}

func storeTestMessage(t *testing.T, core *Engine, sessionID, text string) {
	t.Helper()
	core.mu.Lock()
	defer core.mu.Unlock()
	if err := core.journal.EnsureLoaded(sessionID); err != nil {
		t.Fatal(err)
	}
	core.journal.AppendMessage(contracts.SendMessage{SessionID: sessionID, Text: text}.UserMessage(contracts.NewID("message"), time.Now()))
	core.journal.Transcripts[sessionID].History = append(core.journal.Transcripts[sessionID].History, model.Message{Role: "user", Text: text})
	core.journal.Transcripts[sessionID].Context = model.CloneMessages(core.journal.Transcripts[sessionID].History)
	core.journal.MarkDirty(sessionID)
	if err := core.persistLocked(); err != nil {
		t.Fatal(err)
	}
}

func TestConversationStorageSwitchKeepsHistoryAndWorkspaceAtOrigin(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	ctx := context.Background()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	old := core.state.Sessions[0]
	firstRoot := core.storage.Directory()
	storeTestMessage(t, core, old.ID, "historical-private-body")
	next := filepath.Join(home, "second-data")
	if err := core.ChangeStorage(ctx, contracts.ChangeStorage{Path: next}); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(next, "sessions", old.ID)); !os.IsNotExist(err) {
		t.Fatal("switch copied a historical session", err)
	}
	core = openStorageTestCore(t, home)
	defer core.Close()
	if core.storage.Directory() != next || core.storage.ConfigDirectory() != firstRoot {
		t.Fatal("configuration moved with the runtime root")
	}
	index := core.state.SessionIndex(old.ID)
	if core.state.Sessions[index].CWD != old.CWD || core.state.Sessions[index].StorageRootID != old.StorageRootID {
		t.Fatal("old conversation changed storage identity")
	}
	core.mu.Lock()
	err := core.journal.EnsureLoaded(old.ID)
	history := model.CloneMessages(core.journal.Transcripts[old.ID].History)
	core.mu.Unlock()
	if err != nil || len(history) != 1 || history[0].Text != "historical-private-body" {
		t.Fatal("history was not reconstructed across roots")
	}
	storeTestMessage(t, core, old.ID, "continued-in-original-root")
	oldData, err := os.ReadFile(filepath.Join(firstRoot, "sessions", old.ID, storage.SessionJournal))
	if err != nil || !bytes.Contains(oldData, []byte("continued-in-original-root")) {
		t.Fatal("continuation was not saved at origin", err)
	}
	if err := core.CreateSession(ctx, contracts.CreateSession{RequestID: "one-new-conversation"}); err != nil {
		t.Fatal(err)
	}
	fresh := core.state.Sessions[0]
	if fresh.StorageRootID == old.StorageRootID || fresh.CWD != filepath.Join(next, "workspaces", fresh.ID) {
		t.Fatalf("new conversation did not bind current root: %+v", fresh)
	}
	count := len(core.state.Sessions)
	if err := core.CreateSession(ctx, contracts.CreateSession{RequestID: "one-new-conversation"}); err != nil || len(core.state.Sessions) != count {
		t.Fatal("creation retry allocated another directory", err)
	}
	data, err := os.ReadFile(filepath.Join(firstRoot, "engine.json"))
	if err != nil || bytes.Contains(data, []byte("historical-private-body")) {
		t.Fatal("large transcript leaked into fixed configuration", err)
	}
}

func TestIndependentConversationDirectoriesAndDerivedWorkspace(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx := context.Background()
	for range 2 {
		if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
			t.Fatal(err)
		}
	}
	first, second := core.state.Sessions[0], core.state.Sessions[1]
	if !sessionstore.ValidSessionDirectoryID(first.ID) || !sessionstore.ValidSessionDirectoryID(second.ID) || first.CWD == second.CWD {
		t.Fatal("independent conversations share their working directory")
	}
	if err := os.WriteFile(filepath.Join(first.CWD, "only-here.txt"), []byte("result"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(second.CWD, "only-here.txt")); !os.IsNotExist(err) {
		t.Fatal("unrelated workspace saw another conversation's files")
	}
	if err := core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkSideChat, SessionID: first.ID}); err != nil {
		t.Fatal(err)
	}
	child := core.state.Sessions[0]
	if child.ID == first.ID || child.CWD != first.CWD {
		t.Fatal("derived conversation lost its shared workspace")
	}
	if err := core.DeleteSession(ctx, contracts.DeleteSession{ID: child.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(filepath.Join(first.CWD, "only-here.txt")); err != nil {
		t.Fatal("deleting a conversation removed shared working files", err)
	}
}

func TestOfflineHistoricalRootDoesNotBecomeEmptyConversation(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	first := filepath.Join(home, "first-data")
	if err := core.storage.RequestDirectory(first); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	old := core.state.Sessions[0]
	storeTestMessage(t, core, old.ID, "must-not-disappear")
	second := filepath.Join(home, "second-data")
	if err := core.storage.RequestDirectory(second); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	offline := first + "-offline"
	if err := os.Rename(first, offline); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	defer core.Close()
	if core.state.Sessions[core.state.SessionIndex(old.ID)].StorageError == "" {
		t.Fatal("offline history was exposed as an empty usable conversation")
	}
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal("offline old root blocked a new conversation", err)
	}
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: old.ID, Text: "continue"}); err == nil {
		t.Fatal("an offline conversation accepted new execution")
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("offline storage was silently recreated")
	}
	if err := os.Rename(offline, first); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	err := core.journal.EnsureLoaded(old.ID)
	core.mu.Unlock()
	if err != nil || len(core.journal.Transcripts[old.ID].History) != 1 {
		t.Fatal("reattached history could not be restored", err)
	}
}

func TestConversationCommitFailureKeepsPreviousRecord(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	storeTestMessage(t, core, session.ID, "committed history")
	previous := core.journal.Records[session.ID]
	index := filepath.Join(core.storage.ConfigDirectory(), "engine.json")
	backup := index + ".test-backup"
	if err := os.Rename(index, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(index, 0700); err != nil {
		t.Fatal(err)
	}
	title := "uncommitted title"
	err := core.UpdateSession(t.Context(), contracts.UpdateSession{ID: session.ID, Title: &title})
	if err == nil {
		t.Fatal("blocked index accepted a conversation change")
	}
	if core.journal.Records[session.ID] != previous || core.state.Sessions[0].Title != session.Title {
		t.Fatal("failed commit advanced the record or left changed memory")
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, index); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	defer core.Close()
	core.mu.Lock()
	err = core.journal.EnsureLoaded(session.ID)
	titleAfterRestart := core.state.Sessions[core.state.SessionIndex(session.ID)].Title
	historyAfterRestart := model.CloneMessages(core.journal.Transcripts[session.ID].History)
	core.mu.Unlock()
	if err != nil || titleAfterRestart != session.Title || len(historyAfterRestart) != 1 {
		t.Fatal("a rejected operation changed the restarted conversation")
	}
}

func TestLateLoadFailedCommandDoesNotLoseHistory(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	storeTestMessage(t, core, session.ID, "late-loaded-body")
	core.mu.Lock()
	delete(core.journal.Transcripts, session.ID)
	delete(core.state.Messages, session.ID)
	core.mu.Unlock()
	err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: session.ID, Text: "fails without a model"})
	if err == nil {
		t.Fatal("missing provider accepted")
	}
	releaseView := pinSessionView(t, core, session.ID)
	defer releaseView()
	if len(core.journal.Transcripts[session.ID].History) != 1 || core.journal.Transcripts[session.ID].History[0].Text != "late-loaded-body" {
		t.Fatal("failed validation erased lazily restored history")
	}
	storeTestMessage(t, core, session.ID, "continued")
	data, err := os.ReadFile(filepath.Join(core.storage.Directory(), "sessions", session.ID, storage.SessionJournal))
	if err != nil || !bytes.Contains(data, []byte("late-loaded-body")) {
		t.Fatal("continued record lost restored history", err)
	}
}

func TestLargeConversationDataStaysOutsideConfigurationIndex(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	core.mu.Lock()
	body := "private-large-runtime-data-" + strings.Repeat("x", 128<<10)
	core.state.Sessions[0].Goal = &contracts.SessionGoal{ID: "goal-test", Objective: "Track indexed progress", Status: contracts.GoalPaused}
	core.state.Changes = append(core.state.Changes, contracts.Change{ID: "diff-test", SessionID: session.ID, NewContent: body})
	core.state.Terminals = append(core.state.Terminals, contracts.Terminal{ID: "terminal-test", SessionID: session.ID, Output: body})
	err := core.persistLocked(session.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(core.storage.ConfigDirectory(), "engine.json"))
	if err != nil || bytes.Contains(data, []byte("private-large-runtime-data-")) {
		t.Fatal("large diff or terminal payload leaked into the configuration index", err)
	}
	if !bytes.Contains(data, []byte("Track indexed progress")) {
		t.Fatal("the goal is missing from the session index")
	}
	directory := filepath.Join(core.storage.Directory(), "sessions", session.ID)
	for range 3 {
		storeTestMessage(t, core, session.ID, "next revision")
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("full transcript versions accumulated: %d files", len(entries))
	}
}

func TestDirtyPersistenceSkipsUnchangedConversationThatCannotEncode(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	for range 2 {
		if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
			t.Fatal(err)
		}
	}
	target, unchanged := core.state.Sessions[0], core.state.Sessions[1]
	releaseTarget := pinSessionView(t, core, target.ID)
	defer releaseTarget()
	releaseUnchanged := pinSessionView(t, core, unchanged.ID)
	defer releaseUnchanged()
	core.mu.Lock()
	// A year outside JSON's supported RFC 3339 range makes the historical
	// execution record unencodable. It is intentionally left unchanged so a
	// targeted save must not inspect it.
	core.state.Messages[unchanged.ID] = []contracts.Message{{SessionID: unchanged.ID, Role: "user", CreatedAt: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), Blocks: []contracts.Block{{Kind: "text", Text: "corrupt in-memory history"}}}}
	title := "targeted update"
	core.state.Sessions[core.state.SessionIndex(target.ID)].Title = title
	err := core.persistLocked(target.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatalf("targeted save was blocked by unchanged history: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(core.storage.Directory(), "sessions", target.ID, storage.SessionJournal))
	if err != nil || !bytes.Contains(data, []byte(title)) {
		t.Fatalf("target conversation was not saved: %v", err)
	}
}

func TestDirtyPersistenceIsolatesEncodingFailureAndRetries(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	defer core.mu.Unlock()
	bad := newTestSession(t, core, "", "previous title")
	good := newTestSession(t, core, "", "other conversation")
	if err := core.persistLocked(bad.ID, good.ID); err != nil {
		t.Fatal(err)
	}
	previous := core.journal.Records[bad.ID]
	core.state.Sessions[core.state.SessionIndex(bad.ID)].Title = "pending title"
	core.state.Messages[bad.ID] = []contracts.Message{{
		SessionID: bad.ID, Role: "user", CreatedAt: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC),
	}}
	if err := core.persistLocked(bad.ID); err == nil {
		t.Fatal("required conversation with an invalid timestamp was accepted")
	}
	core.journal.Transcripts[good.ID].History = []model.Message{{Role: "user", Text: "must survive"}}
	if err := core.persistLocked(good.ID); err != nil {
		t.Fatalf("one unencodable conversation blocked an unrelated save: %v", err)
	}
	if _, dirty := core.journal.Dirty[bad.ID]; !dirty || len(core.journal.Errors) != 1 ||
		core.state.Sessions[core.state.SessionIndex(bad.ID)].StorageError == "" {
		t.Fatal("failed conversation lost its pending data or error")
	}
	data, err := os.ReadFile(filepath.Join(core.storage.ConfigDirectory(), "engine.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index sessionstore.Index
	if err := json.Unmarshal(data, &index); err != nil {
		t.Fatal(err)
	}
	if index.Records[bad.ID] != previous || index.Snapshot.Sessions[core.state.SessionIndex(bad.ID)].Title != bad.Title {
		t.Fatal("index published a change whose conversation record was not saved")
	}
	saved, err := core.journal.Read(good, index.Records[good.ID])
	if err != nil || len(saved.History) != 1 || saved.History[0].Text != "must survive" {
		t.Fatalf("unrelated conversation was not durable: %v", err)
	}
	core.state.Messages[bad.ID][0].CreatedAt = time.Now()
	if err := core.persistLocked(); err != nil {
		t.Fatal(err)
	}
	if _, dirty := core.journal.Dirty[bad.ID]; dirty || len(core.journal.Errors) != 0 ||
		core.state.Sessions[core.state.SessionIndex(bad.ID)].StorageError != "" || core.journal.Records[bad.ID] == previous {
		t.Fatal("successful retry did not settle the failed conversation")
	}
}

func TestConversationRollbackPreservesPreexistingRecord(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	defer core.mu.Unlock()
	session := newTestSession(t, core, "", "first")
	if err := core.persistLocked(session.ID); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(core.storage.Directory(), "sessions", session.ID, storage.SessionJournal)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	core.state.Sessions[0].Title = "second"
	if err := core.persistLocked(session.ID); err != nil {
		t.Fatal(err)
	}
	current := core.journal.Records[session.ID]
	committed, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(committed, original) || len(committed) == len(original) {
		t.Fatal("new revision did not extend the journal", err)
	}
	index := filepath.Join(core.storage.ConfigDirectory(), "engine.json")
	if err := os.Rename(index, index+".held"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(index, 0700); err != nil {
		t.Fatal(err)
	}
	core.state.Sessions[0].Title = "first"
	if err := core.persistLocked(session.ID); err == nil {
		t.Fatal("blocked index accepted a reused record")
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.HasPrefix(got, committed) {
		t.Fatalf("rollback removed a preexisting record: %v", err)
	}
	disk, readErr := core.journal.Read(session, current)
	if readErr != nil || disk.Session.Title != "second" {
		t.Fatal("unpublished revision became visible", readErr)
	}
	if core.journal.Records[session.ID] != current {
		t.Fatal("failed transaction changed committed record")
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(index+".held", index); err != nil {
		t.Fatal(err)
	}
}

func TestConversationSaveRechecksCachedRecord(t *testing.T) {
	for _, damage := range []string{"missing", "modified"} {
		t.Run(damage, func(t *testing.T) {
			core := openStorageTestCore(t, t.TempDir())
			defer core.Close()
			core.mu.Lock()
			defer core.mu.Unlock()
			session := newTestSession(t, core, "", "cached conversation")
			core.journal.Transcripts[session.ID].History = []model.Message{{Role: "user", Text: "saved body"}}
			if err := core.persistLocked(session.ID); err != nil {
				t.Fatal(err)
			}
			record := core.journal.Records[session.ID]
			path := filepath.Join(core.storage.Directory(), "sessions", session.ID, storage.SessionJournal)
			if damage == "missing" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := core.persistLocked(session.ID); err == nil || core.journal.Records[session.ID] != record {
					t.Fatal("a missing journal was recreated without its historical branches")
				}
				return
			}
			const replacement = "unowned content"
			if err := os.WriteFile(path, []byte(replacement), 0600); err != nil {
				t.Fatal(err)
			}
			if err := core.persistLocked(session.ID); err == nil {
				t.Fatal("accepted a cached record whose contents changed")
			}
			if body, err := os.ReadFile(path); err != nil || string(body) != replacement {
				t.Fatalf("overwrote unverified content: %v", err)
			}
		})
	}
}

func TestSessionRecordCleanupLeavesUnknownRecords(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	directory := filepath.Join(core.storage.Directory(), "sessions", session.ID)
	body, err := os.ReadFile(filepath.Join(directory, storage.SessionJournal))
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(directory, "unrelated.jsonl")
	if err := os.WriteFile(other, body, 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: session.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if got, err := os.ReadFile(other); err != nil || !bytes.Equal(got, body) {
		t.Fatal("removed unrelated session data", err)
	}
}

func TestSessionRestartDiscardsUncommittedSuffix(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	storeTestMessage(t, core, session.ID, "complete")
	path := filepath.Join(core.storage.Directory(), "sessions", session.ID, storage.SessionJournal)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tail := []byte(`{"type":"message","id":"cut-off`)
	if err := os.WriteFile(path, append(bytes.Clone(before), tail...), 0600); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	defer core.Close()
	snap, err := core.Snapshot(t.Context(), session.ID)
	if err != nil || len(snap.Messages[session.ID]) != 1 || contracts.MessageText(snap.Messages[session.ID][0]) != "complete" {
		t.Fatal("partial data replaced the committed exchange", err)
	}
	storeTestMessage(t, core, session.ID, "next")
	after, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(after, before) || bytes.Contains(after, tail) || !bytes.Contains(after, []byte("next")) {
		t.Fatal("journal suffix was not safely replaced", err)
	}
}

func TestSessionDirectoriesCannotEscapeRuntimeRoot(t *testing.T) {
	for _, name := range []string{"sessions", "workspaces"} {
		t.Run(name, func(t *testing.T) {
			core := openStorageTestCore(t, t.TempDir())
			defer core.Close()
			outside := t.TempDir()
			directory := filepath.Join(core.storage.Directory(), name)
			if err := os.Remove(directory); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, directory); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("symlink privilege unavailable: %v", err)
				}
				t.Fatal(err)
			}
			if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err == nil {
				t.Fatal("external linked directory was accepted for a conversation")
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) != 0 {
				t.Fatal("session reservation escaped the runtime root", err)
			}
		})
	}
}

func TestConversationDirectoryCannotAliasAnotherConversation(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	for range 2 {
		if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
			t.Fatal(err)
		}
	}
	first, second := core.state.Sessions[0], core.state.Sessions[1]
	storeTestMessage(t, core, first.ID, "first private history")
	storeTestMessage(t, core, second.ID, "second private history")
	folder := filepath.Join(core.storage.Directory(), "sessions", first.ID)
	original := folder + "-original"
	if err := os.Rename(folder, original); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(second.ID, folder); err != nil {
		_ = os.Rename(original, folder)
		if runtime.GOOS == "windows" {
			t.Skipf("symlink privilege unavailable: %v", err)
		}
		t.Fatal(err)
	}
	defer func() {
		_ = os.Remove(folder)
		_ = os.Rename(original, folder)
	}()
	title := "must not write into another conversation"
	if err := core.UpdateSession(t.Context(), contracts.UpdateSession{ID: first.ID, Title: &title}); err == nil {
		t.Fatal("a link to another conversation's directory was accepted")
	}
	body, err := os.ReadFile(filepath.Join(core.storage.Directory(), "sessions", second.ID, storage.SessionJournal))
	if err != nil || !bytes.Contains(body, []byte("second private history")) {
		t.Fatal("another conversation's committed history was removed", err)
	}
}

func TestCloseFlushesOnlineConversationWhenHistoricalRootIsOffline(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = core.Close() })
	firstRoot := filepath.Join(home, "first")
	if err := core.storage.RequestDirectory(firstRoot); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	old := core.state.Sessions[0]
	storeTestMessage(t, core, old.ID, "committed old history")
	secondRoot := filepath.Join(home, "second")
	if err := core.storage.RequestDirectory(secondRoot); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	fresh := core.state.Sessions[0]
	core.mu.Lock()
	var ensureErr error
	for _, session := range []contracts.Session{old, fresh} {
		if ensureErr = core.journal.EnsureLoaded(session.ID); ensureErr != nil {
			break
		}
		core.journal.AppendMessage(contracts.SendMessage{SessionID: session.ID, Text: "pending final flush"}.UserMessage(contracts.NewID("message"), time.Now()))
		core.journal.Transcripts[session.ID].History = append(core.journal.Transcripts[session.ID].History, model.Message{Role: "user", Text: "pending final flush"})
		core.state.Sessions[core.state.SessionIndex(session.ID)].Title = "Uncommitted title"
		core.journal.MarkDirty(session.ID)
	}
	core.mu.Unlock()
	if ensureErr != nil {
		t.Fatal(ensureErr)
	}
	// Windows deliberately holds the registered root lock open. Hiding its
	// identity marker makes Resolve unavailable without renaming an open root.
	marker := filepath.Join(firstRoot, ".gcode-root.json")
	offline := marker + ".offline"
	if err := os.Rename(marker, offline); err != nil {
		t.Fatal(err)
	}
	err := core.Close()
	if err == nil {
		t.Fatal("shutdown concealed unsaved historical data")
	}
	if again := core.Close(); again != err {
		t.Fatalf("repeated shutdown reported %v after final save returned %v", again, err)
	}
	if err := os.Rename(offline, marker); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	defer core.Close()
	if core.state.Sessions[core.state.SessionIndex(old.ID)].Title != old.Title {
		t.Fatal("the index committed metadata for a conversation whose record could not be saved")
	}
	core.mu.Lock()
	ensureErr = core.journal.EnsureLoaded(fresh.ID)
	if ensureErr == nil {
		ensureErr = core.journal.EnsureLoaded(old.ID)
	}
	freshHistory := model.CloneMessages(core.journal.Transcripts[fresh.ID].History)
	oldHistory := model.CloneMessages(core.journal.Transcripts[old.ID].History)
	core.mu.Unlock()
	if ensureErr != nil {
		t.Fatal(ensureErr)
	}
	if len(freshHistory) != 1 || freshHistory[0].Text != "pending final flush" {
		t.Fatal("an offline historical root prevented the online conversation's final flush")
	}
	if len(oldHistory) != 1 || oldHistory[0].Text != "committed old history" {
		t.Fatal("an offline save overwrote previously committed history")
	}
}

func TestCompoundSessionChangesRollBackIfAnyRecordCannotCommit(t *testing.T) {
	for _, kind := range []string{"group.delete", "session.reorder", "session.project.reorder"} {
		t.Run(kind, func(t *testing.T) {
			core := openStorageTestCore(t, t.TempDir())
			defer core.Close()
			core.mu.Lock()
			first := newTestSession(t, core, "", "First")
			second := newTestSession(t, core, "", "Second")
			core.state.SessionGroups = []contracts.SessionGroup{{ID: "group", Title: "Group"}}
			for rank, session := range []contracts.Session{first, second} {
				index := core.state.SessionIndex(session.ID)
				core.state.Sessions[index].GroupID, core.state.Sessions[index].GroupOrder = "group", rank
				if kind == "session.project.reorder" {
					core.state.Sessions[index].ProjectID = "project"
				}
			}
			err := core.persistLocked(first.ID, second.ID)
			before := contracts.CloneSnapshot(core.state)
			beforeRecord := core.journal.Records[first.ID]
			core.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			folder := filepath.Join(core.storage.Directory(), "sessions", first.ID)
			backup := folder + ".blocked"
			if err := os.Rename(folder, backup); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(folder, []byte("unavailable conversation directory"), 0600); err != nil {
				_ = os.Rename(backup, folder)
				t.Fatal(err)
			}
			defer func() {
				_ = os.Remove(folder)
				_ = os.Rename(backup, folder)
			}()
			var command contracts.Operation = contracts.DeleteGroup{ID: "group"}
			if kind == "session.reorder" {
				command = contracts.ReorderSession{Reorder: &contracts.ReorderInput{
					SourceID: first.ID, TargetID: second.ID, GroupID: "group", After: true,
				}}
			}
			if kind == "session.project.reorder" {
				command = contracts.ReorderProjectSession{Reorder: &contracts.ReorderInput{
					SourceID: first.ID, TargetID: second.ID, After: true,
				}}
			}
			if err := command.Apply(t.Context(), core); err == nil {
				t.Fatal("a compound change succeeded without saving every affected conversation")
			}
			state, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(state.SessionGroups) != len(before.SessionGroups) || core.journal.Records[first.ID] != beforeRecord {
				t.Fatal("failed compound change replaced its committed group or record")
			}
			for _, session := range state.Sessions {
				for _, previous := range before.Sessions {
					if session.ID == previous.ID && (session.GroupID != previous.GroupID || session.GroupOrder != previous.GroupOrder || session.ProjectOrder != previous.ProjectOrder) {
						t.Fatal("failed compound change left partially updated session ordering")
					}
				}
			}
		})
	}
}
