package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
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
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("committed delete retained owned trajectory: %v", err)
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
