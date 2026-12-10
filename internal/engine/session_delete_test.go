package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestSessionDeleteFailureKeepsTrajectoryUntilIndexCommit(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	setCallTrajectoryEnabled(t, core, true)
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	session := state.Sessions[0]
	core.mu.Lock()
	core.sessionLogf(session, "run.started")
	core.mu.Unlock()
	if err := storage.AppendWorkflowLog(core.storage, session.StorageRootID, session.ID, "run-test", []byte("workflow test\n")); err != nil {
		t.Fatal(err)
	}
	workflowLog := filepath.Join(core.storage.Directory(), "logs", "session", session.ID, "workflow", "run-test.log")
	logFile := filepath.Join(core.storage.Directory(), "logs", "session", session.ID+".log")
	if _, err := os.Stat(logFile); err != nil {
		t.Fatal(err)
	}
	if err := core.writeTrajectory(session, contracts.ModelInvocation{
		SessionID: session.ID, Invocation: model.Invocation{ID: "delete", Attempt: 1, StartedAt: time.Unix(1, 0), System: "retained diagnostic"},
	}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(core.storage.Directory(), "sessions", session.ID, "trajectory", "call-0000000001000000000-delete-001.json")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(core.storage.ConfigDirectory(), "engine.json")
	if err := os.Rename(index, index+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(index, 0700); err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.delete", ID: session.ID}); err == nil {
		t.Fatal("delete succeeded without index commit")
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(logFile); err != nil {
		t.Fatalf("failed delete changed session log: %v", err)
	}
	after, err := os.ReadFile(file)
	if err != nil || string(after) != string(before) {
		t.Fatalf("failed delete changed trajectory: %q, %v", after, err)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(index+".saved", index); err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.delete", ID: session.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(workflowLog); !os.IsNotExist(err) {
		t.Fatalf("committed delete retained workflow log: %v", err)
	}
	if _, err := os.Stat(logFile); !os.IsNotExist(err) {
		t.Fatalf("committed delete retained session log: %v", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("committed delete retained owned trajectory: %v", err)
	}
}

func TestProjectDeleteRemovesSessionWorkflowLogs(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx := t.Context()
	if err := core.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	projectID := state.Projects[0].ID
	if err := core.Execute(ctx, contracts.Command{Kind: "session.create", ProjectID: projectID}); err != nil {
		t.Fatal(err)
	}
	state, err = core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	session := state.Sessions[0]
	if err := storage.AppendWorkflowLog(core.storage, session.StorageRootID, session.ID, "run-test", []byte("test\n")); err != nil {
		t.Fatal(err)
	}
	if err := core.storage.RequestDirectory(filepath.Join(t.TempDir(), "custom")); err != nil {
		t.Fatal(err)
	}
	roots := core.storage.Roots()
	if len(roots) != 2 {
		t.Fatalf("expected two registered roots, got %d", len(roots))
	}
	for _, root := range roots {
		if root.ID != session.StorageRootID {
			if err := storage.AppendSessionLog(core.storage, root.ID, session.ID, []byte("session test\n")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := core.Execute(ctx, contracts.Command{Kind: "project.delete", ID: projectID}); err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		for _, name := range []string{session.ID, session.ID + ".log"} {
			path := filepath.Join(root.Directory, "logs", "session", name)
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("project delete retained %s: %v", path, err)
			}
		}
	}
}

func sessionCleanupDone(core *Engine) <-chan struct{} {
	core.mu.Lock()
	defer core.mu.Unlock()
	return core.cleanupDone
}

func waitSessionCleanup(t *testing.T, core *Engine) {
	t.Helper()
	done := sessionCleanupDone(core)
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("session cleanup did not finish")
	}
}

func TestSessionDeletesCommitWhileCleanupWorkerIsBlocked(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	const count = 5
	var ids, bodies [count]string
	for i := range count {
		if err := core.Execute(ctx, contracts.Command{Kind: "session.create"}); err != nil {
			t.Fatal(err)
		}
		core.mu.Lock()
		sid := core.state.Sessions[0].ID
		record := core.sessionRecords[sid]
		core.mu.Unlock()
		if record == "" {
			t.Fatalf("session %s has no stored body", sid)
		}
		ids[i] = sid
		bodies[i] = filepath.Join(core.storage.Directory(), "sessions", sid, record+".json")
		if _, err := os.Stat(bodies[i]); err != nil {
			t.Fatalf("session %s body is missing before deletion: %v", sid, err)
		}
	}
	if err := core.Execute(ctx, contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}

	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	finished := make(chan string, count)
	core.mu.Lock()
	keptID := core.state.Sessions[0].ID
	if core.sessionTools == nil {
		core.sessionTools = make(map[string]*sessionToolSet)
	}
	for i, sid := range ids {
		core.sessionTools[sid] = &sessionToolSet{cleanup: func() {
			if i == 0 {
				close(entered)
				<-release
			}
			finished <- sid
		}}
	}
	core.mu.Unlock()

	events, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := <-events
	if initial.Snapshot == nil {
		t.Fatal("subscription has no initial snapshot")
	}
	view := *initial.Snapshot
	indexPath := filepath.Join(core.storage.ConfigDirectory(), "engine.json")
	type deleteResult struct {
		done <-chan struct{}
		err  error
	}
	var workerDone <-chan struct{}
	for i, sid := range ids {
		deleted := make(chan deleteResult, 1)
		started := time.Now()
		go func() {
			err := core.Execute(ctx, contracts.Command{Kind: "session.delete", ID: sid})
			deleted <- deleteResult{done: sessionCleanupDone(core), err: err}
		}()
		var result deleteResult
		select {
		case result = <-deleted:
			if result.err != nil {
				t.Fatalf("delete %s: %v", sid, result.err)
			}
			t.Logf("deletion %d committed in %s", i+1, time.Since(started))
		case <-ctx.Done():
			t.Fatalf("delete %s did not return with an accessible cleanup channel", sid)
		}
		if i == 0 {
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("cleanup worker did not reach the first owner")
			}
			workerDone = result.done
			if workerDone == nil {
				t.Fatal("cleanup reports idle while the first owner is blocked")
			}
		}
		if result.done != workerDone {
			t.Fatalf("delete %s changed the running cleanup completion channel", sid)
		}

		var event contracts.Event
		for event.Kind != "session.deleted" {
			select {
			case next, ok := <-events:
				if !ok {
					t.Fatal("subscription closed")
				}
				event = next
				var err error
				view, _, err = contracts.FoldEvent(view, event)
				if err != nil {
					t.Fatalf("fold %s: %v", event.Kind, err)
				}
			default:
				t.Fatalf("delete %s returned before publishing its deletion event", sid)
			}
		}
		data, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		var index diskState
		if err := json.Unmarshal(data, &index); err != nil {
			t.Fatal(err)
		}
		if _, ok := index.Records[sid]; ok {
			t.Fatalf("delete %s returned with its body still indexed", sid)
		}
		want := append(slices.Clone(ids[i+1:]), keptID)
		for _, source := range []struct {
			name     string
			sessions []contracts.Session
		}{
			{"subscription", view.Sessions},
			{"disk index", index.Snapshot.Sessions},
		} {
			if len(source.sessions) != len(want) {
				t.Fatalf("delete %s left %d sessions in %s, want %d", sid, len(source.sessions), source.name, len(want))
			}
			for _, expected := range want {
				if !slices.ContainsFunc(source.sessions, func(s contracts.Session) bool { return s.ID == expected }) {
					t.Fatalf("delete %s removed session %s from %s", sid, expected, source.name)
				}
			}
		}
	}
	select {
	case <-workerDone:
		t.Fatal("cleanup reported completion before the first owner was released")
	default:
	}
	for _, body := range bodies[1:] {
		if _, err := os.Stat(body); err != nil {
			t.Fatalf("queued session body was reclaimed before the first owner was released: %v", err)
		}
	}

	unblock()
	waitSessionCleanup(t, core)
	if sessionCleanupDone(core) != nil {
		t.Fatal("worker did not return to idle after draining the queue")
	}
	for i, sid := range ids {
		select {
		case got := <-finished:
			if got != sid {
				t.Fatalf("cleanup %d finalized owner %s, want %s", i, got, sid)
			}
		default:
			t.Fatalf("queue drained without finalizing owner %s", sid)
		}
		if _, err := os.Stat(bodies[i]); !os.IsNotExist(err) {
			t.Fatalf("session %s body survived cleanup: %v", sid, err)
		}
	}
}

func TestSessionDeleteWithoutAssetsSkipsUnrelatedHistory(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	for range 2 {
		if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create"}); err != nil {
			t.Fatal(err)
		}
	}
	core.mu.Lock()
	target, unrelated := core.state.Sessions[0], core.state.Sessions[1]
	targetRecord := core.sessionRecords[target.ID]
	unrelatedRecord := core.sessionRecords[unrelated.ID]
	delete(core.toolOutputRefs, unrelated.ID)
	core.mu.Unlock()
	root := core.storage.Directory()
	if err := os.Remove(filepath.Join(root, "sessions", unrelated.ID, unrelatedRecord+".json")); err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.delete", ID: target.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(filepath.Join(root, "sessions", target.ID, targetRecord+".json")); !os.IsNotExist(err) {
		t.Fatalf("cleanup without assets depended on unrelated history: %v", err)
	}
	core.mu.Lock()
	_, pending := core.pendingSessionCleanup[target.ID]
	core.mu.Unlock()
	if pending {
		t.Fatal("cleanup without assets remained pending")
	}
}

func TestSessionCleanupRetriesAfterStorageRetry(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	defer core.Close()
	for range 3 {
		if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create"}); err != nil {
			t.Fatal(err)
		}
	}
	core.mu.Lock()
	target, offline := core.state.Sessions[0], core.state.Sessions[1]
	survivor := core.state.Sessions[2]
	targetRecord, offlineRecord := core.sessionRecords[target.ID], core.sessionRecords[offline.ID]
	var ownerCleanupCalls atomic.Int32
	if core.sessionTools == nil {
		core.sessionTools = make(map[string]*sessionToolSet)
	}
	core.sessionTools[target.ID] = &sessionToolSet{cleanup: func() { ownerCleanupCalls.Add(1) }}
	core.mu.Unlock()
	root := core.storage.Directory()
	targetBody := filepath.Join(root, "sessions", target.ID, targetRecord+".json")
	offlineBody := filepath.Join(root, "sessions", offline.ID, offlineRecord+".json")
	marker := filepath.Join(root, ".gcode-root.json")
	if err := os.Rename(marker, marker+".offline"); err != nil {
		t.Fatal(err)
	}
	restored := false
	defer func() {
		if !restored {
			_ = os.Rename(marker+".offline", marker)
		}
	}()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.delete", ID: target.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(targetBody); err != nil {
		t.Fatalf("failed cleanup removed the source record: %v", err)
	}
	core.mu.Lock()
	_, pending := core.pendingSessionCleanup[target.ID]
	core.mu.Unlock()
	if !pending {
		t.Fatal("failed cleanup was not retained as a durable pending record")
	}

	// A long-offline root must not block a different deletion from committing.
	deleted := make(chan error, 1)
	go func() {
		deleted <- core.Execute(t.Context(), contracts.Command{Kind: "session.delete", ID: offline.ID})
	}()
	select {
	case err := <-deleted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("another session deletion blocked while the root was offline")
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(offlineBody); err != nil {
		t.Fatalf("offline cleanup removed the second source record: %v", err)
	}

	if err := os.Rename(marker+".offline", marker); err != nil {
		t.Fatal(err)
	}
	restored = true
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.storage.retry", SessionID: survivor.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if got := ownerCleanupCalls.Load(); got != 1 {
		t.Fatalf("session tool owner cleanup calls = %d, want 1", got)
	}
	for _, body := range []string{targetBody, offlineBody} {
		if _, err := os.Stat(body); !os.IsNotExist(err) {
			t.Fatalf("session cleanup retained %s: %v", body, err)
		}
	}
}
