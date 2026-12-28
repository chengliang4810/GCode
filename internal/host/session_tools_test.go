package host

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func sessionTestTool(t *testing.T, tools []agent.Tool, name string) agent.Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Definition().Name == name {
			return tool
		}
	}
	t.Fatalf("missing session tool %s", name)
	return nil
}

func callSessionTestTool(t *testing.T, tools []agent.Tool, name string, args map[string]any) model.ToolOutput {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	out, err := sessionTestTool(t, tools, name).Execute(context.Background(), "", raw)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSessionBackgroundTaskPanelLifecycle(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for range 2 {
		if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
			t.Fatal(err)
		}
	}
	session, other := core.state.Sessions[0], core.state.Sessions[1]
	tools, err := openSessionTools(core, session)
	if err != nil {
		t.Fatal(err)
	}
	events, err := core.Subscribe(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	started := callSessionTestTool(t, tools, "shell", map[string]any{
		"command": "sleep 30", "description": "Background check", "run_in_background": true,
	})
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	// The subscriber keeps its own view: the first frame is a full snapshot and
	// every later metadata frame is the typed delta of the sections it changed.
	var view contracts.Snapshot
	waitFor := func(status string) contracts.BackgroundTask {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatalf("task %s never reached %s", id, status)
			case event, ok := <-events:
				if !ok {
					t.Fatal("subscription closed")
				}
				switch {
				case event.Snapshot != nil:
					view = *event.Snapshot
				case event.Update != nil:
					if _, err := event.Update.ApplyTo(&view); err != nil {
						t.Fatalf("apply %s patch: %v", event.Kind, err)
					}
				default:
					continue
				}
				for _, task := range view.BackgroundTasks {
					if task.ID == id && task.SessionID == session.ID && task.Title == "Background check" && task.Status == status {
						return task
					}
				}
			}
		}
	}
	running := waitFor("running")
	if running.Command != "sleep 30" || running.StartedAt.IsZero() || !running.FinishedAt.IsZero() {
		t.Fatalf("incorrect running task details: %+v", running)
	}
	report := callSessionTestTool(t, tools, "task_status", map[string]any{"task_id": id})
	status := report.Data.(contracts.TaskActivity)
	if status.Status != "running" || status.CurrentTool != "shell" || status.Type != "local_shell" || status.TaskID != id ||
		strings.Contains(report.Text, "sleep 30") || strings.Contains(report.Text, "output") {
		t.Fatalf("unexpected command inspection: %s", report.Text)
	}
	if _, err := core.taskStatusTool(other.ID).Execute(ctx, "", json.RawMessage(`{"task_id":"`+id+`"}`)); err == nil {
		t.Fatal("inspected another conversation's command")
	}
	snapshot, err := core.Snapshot(ctx, other.ID)
	if err != nil || len(snapshot.BackgroundTasks) != 0 {
		t.Fatalf("task leaked into unrelated conversation: %+v, %v", snapshot.BackgroundTasks, err)
	}
	if err := core.StopTask(ctx, contracts.StopTask{SessionID: other.ID, ID: id}); err == nil {
		t.Fatal("another conversation stopped the task")
	}
	if err := core.StopTask(ctx, contracts.StopTask{SessionID: session.ID, ID: id}); err != nil {
		t.Fatal(err)
	}
	stopped := waitFor("killed")
	status = callSessionTestTool(t, tools, "task_status", map[string]any{"task_id": id}).Data.(contracts.TaskActivity)
	if status.Status != "killed" || status.CurrentTool != "" || status.ElapsedSeconds != int64(stopped.FinishedAt.Sub(running.StartedAt)/time.Second) {
		t.Fatalf("unexpected stopped status: %+v", status)
	}
	if !stopped.StartedAt.Equal(running.StartedAt) || stopped.FinishedAt.Before(stopped.StartedAt) || stopped.Error == "" {
		t.Fatalf("incorrect stopped task details: %+v", stopped)
	}
}

func TestSessionDeleteCleanupStopsOnlyOwnedBackgroundTasks(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	for range 2 {
		if err := core.CreateSession(context.Background(), contracts.CreateSession{}); err != nil {
			t.Fatal(err)
		}
	}
	deleted, other := core.state.Sessions[0], core.state.Sessions[1]
	tools, err := openSessionTools(core, deleted)
	if err != nil {
		t.Fatal(err)
	}
	otherTools, err := openSessionTools(core, other)
	if err != nil {
		t.Fatal(err)
	}
	started := callSessionTestTool(t, tools, "shell", map[string]any{"description": "Run test command", "command": "sleep 30", "run_in_background": true})
	taskID := started.Data.(map[string]any)["backgroundTaskId"].(string)
	otherStarted := callSessionTestTool(t, otherTools, "shell", map[string]any{"description": "Run test command", "command": "sleep 0.1; echo survived", "run_in_background": true})
	otherID := otherStarted.Data.(map[string]any)["backgroundTaskId"].(string)
	core.mu.Lock()
	core.runtimeLocked(deleted.ID).FirstTurn()
	otherRuntime := core.runtimeLocked(other.ID)
	otherRuntime.FirstTurn()
	core.mu.Unlock()
	if err := core.DeleteSession(context.Background(), contracts.DeleteSession{ID: deleted.ID}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	detached := core.sessionTools[deleted.ID] == nil && core.runtimes[deleted.ID] == nil
	preserved := core.sessionTools[other.ID] != nil && core.runtimes[other.ID] == otherRuntime
	core.mu.Unlock()
	if !detached || !preserved {
		t.Fatal("delete leaked ownership state or removed unrelated session state")
	}
	waitSessionCleanup(t, core)
	out := callSessionTestTool(t, tools, "bash_output", map[string]any{"task_id": taskID, "block": false})
	if out.Data.(map[string]any)["task"].(map[string]any)["status"] != "killed" {
		t.Fatalf("cleanup finished before owned task exited: %s", out.Text)
	}
	out = callSessionTestTool(t, otherTools, "bash_output", map[string]any{"task_id": otherID, "timeout": 10})
	otherTask := out.Data.(map[string]any)["task"].(map[string]any)
	// Background output includes shell startup warnings from stderr.
	if otherTask["status"] != "completed" || otherTask["exit_code"] != 0 || !strings.HasSuffix(strings.TrimSpace(otherTask["output"].(string)), "survived") {
		t.Fatalf("unrelated task did not complete successfully: %s", out.Text)
	}
	out = callSessionTestTool(t, otherTools, "shell", map[string]any{"description": "Run test command", "command": "echo still-open"})
	if strings.TrimSpace(out.Data.(map[string]any)["stdout"].(string)) != "still-open" {
		t.Fatalf("unrelated owner cannot accept further work: %s", out.Text)
	}
	if _, err := openSessionTools(core, deleted); err == nil {
		t.Fatal("deleted session could recreate an owner")
	}
}

func TestSessionDeletePersistenceFailureKeepsBackgroundOwner(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(context.Background(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	tools, err := openSessionTools(core, session)
	if err != nil {
		t.Fatal(err)
	}
	started := callSessionTestTool(t, tools, "shell", map[string]any{"description": "Run test command", "command": "sleep 30", "run_in_background": true})
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	core.mu.Lock()
	original := core.runtimeLocked(session.ID)
	original.FirstTurn()
	core.mu.Unlock()
	defer blockSessionIndex(t, core)()
	if err := core.DeleteSession(context.Background(), contracts.DeleteSession{ID: session.ID}); err == nil {
		t.Fatal("delete succeeded without saving the index")
	}
	waitSessionCleanup(t, core)
	core.mu.Lock()
	kept := core.state.SessionIndex(session.ID) >= 0 && core.sessionTools[session.ID] != nil && core.runtimes[session.ID] == original
	core.mu.Unlock()
	if !kept {
		t.Fatal("failed delete discarded live session ownership")
	}
	out := callSessionTestTool(t, tools, "bash_output", map[string]any{"task_id": id, "block": false})
	if !strings.Contains(out.Text, `"status":"running"`) {
		t.Fatalf("failed delete killed accepted background work: %s", out.Text)
	}
	out = callSessionTestTool(t, tools, "shell", map[string]any{"description": "Run test command", "command": "echo retained"})
	if strings.TrimSpace(out.Data.(map[string]any)["stdout"].(string)) != "retained" {
		t.Fatalf("failed delete closed its owner: %s", out.Text)
	}
}

func TestHostCloseWaitsForDetachedSessionOwnerCleanup(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	startDeletionTask(t, core, session.ID, func() {
		close(entered)
		<-release
	})
	deleted := make(chan error, 1)
	go func() { deleted <- core.DeleteSession(ctx, contracts.DeleteSession{ID: session.ID}) }()
	select {
	case err := <-deleted:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("delete waited for detached owner cleanup")
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("worker did not reach detached owner cleanup")
	}
	closed := make(chan error, 2)
	go func() { closed <- core.Close() }()
	select {
	case <-core.background.Done():
	case <-ctx.Done():
		t.Fatal("host shutdown did not start")
	}
	go func() { closed <- core.Close() }()
	select {
	case err := <-closed:
		t.Fatalf("host closed while deleted-session cleanup was still pending: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	unblock()
	for range 2 {
		select {
		case err := <-closed:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("host close did not finish after cleanup")
		}
	}
	if sessionCleanupDone(core) != nil {
		t.Fatal("host closed with cleanup still pending")
	}
}

func TestSessionDeleteRemovesStoredBodyAndSessionState(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(context.Background(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	core.mu.Lock()
	record := core.journal.Records[session.ID]
	core.mu.Unlock()
	if record == "" {
		t.Fatal("conversation was not stored before deletion")
	}
	directory := filepath.Join(core.storage.Directory(), "sessions", session.ID)
	body := filepath.Join(directory, "session.jsonl")
	if _, err := os.Stat(body); err != nil {
		t.Fatalf("conversation body missing before deletion: %v", err)
	}
	if err := core.DeleteSession(context.Background(), contracts.DeleteSession{ID: session.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(body); !os.IsNotExist(err) {
		t.Fatalf("conversation body survived deletion: %v", err)
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatalf("conversation directory survived deletion: %v", err)
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	if core.state.SessionIndex(session.ID) >= 0 {
		t.Fatal("deleted conversation is still listed")
	}
	for _, run := range core.state.Runs {
		if run.SessionID == session.ID {
			t.Fatal("deleted conversation still has runs")
		}
	}
	for _, change := range core.state.Changes {
		if change.SessionID == session.ID {
			t.Fatal("deleted conversation still has changes")
		}
	}
	if _, ok := core.journal.Records[session.ID]; ok {
		t.Fatal("deleted conversation still has a stored record")
	}
}

func blockSessionIndex(t *testing.T, core *Host) func() {
	t.Helper()
	path := filepath.Join(core.storage.ConfigDirectory(), "index.json")
	backup := path + ".test-backup"
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		_ = os.Rename(backup, path)
		t.Fatal(err)
	}
	return sync.OnceFunc(func() {
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
		if err := os.Rename(backup, path); err != nil {
			t.Error(err)
		}
	})
}
