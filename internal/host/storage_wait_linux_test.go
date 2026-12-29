package host

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/modelcatalog"
	"gcode/internal/remote"
	"gcode/internal/storage"

	"golang.org/x/sys/unix"
)

// Only the child sees the mount. Never fill the machine's actual temp volume.
func TestRunOnFullDisk(t *testing.T) {
	if os.Getenv("GCODE_TEST_PRIVATE_TMPFS") == "" {
		if err := exec.Command("unshare", "-Ur", "-m", "--propagation", "private", "true").Run(); err != nil {
			t.Skipf("private user and mount namespaces unavailable: %v", err)
		}
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "unshare", "-Ur", "-m", "--propagation", "private", "sh", "-ec", `
			mount -t tmpfs -o size=8M,nodev,nosuid tmpfs "$1"
			mkdir "$1/data"
			mount -t tmpfs -o size=8M,nodev,nosuid tmpfs "$1/data"
			export GCODE_TEST_PRIVATE_TMPFS=1 TMPDIR="$1" HOME="$1"
			exec "$2" -test.run '^TestRunOnFullDisk$' -test.v -test.timeout=100s
		`, "disk-test", t.TempDir(), exe)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated run: %v\n%s", err, output)
		}
		t.Logf("%s", output)
		return
	}
	t.Run("background-goal", func(t *testing.T) { backgroundOnFullDisk(t, false) })
	t.Run("pause-background", func(t *testing.T) { backgroundOnFullDisk(t, true) })
	t.Run("settlement", func(t *testing.T) { settleOnFullDisk(t, false) })
	t.Run("stop-settlement", func(t *testing.T) { settleOnFullDisk(t, true) })
	for _, scenario := range []string{"reply", "index", "cleanup", "tool", "stream", "stop-stream", "stop-goal", "shutdown"} {
		t.Run(scenario, func(t *testing.T) {
			runOnFullDisk(t, scenario)
		})
	}
}

func fillTestVolume(t *testing.T, filler string) {
	t.Helper()
	var stat unix.Statfs_t
	if err := unix.Statfs(filepath.Dir(filler), &stat); err != nil || stat.Type != unix.TMPFS_MAGIC || stat.Blocks*uint64(stat.Bsize) != 8<<20 {
		t.Fatal("expected an isolated 8 MiB tmpfs")
	}
	if err := os.WriteFile(filler, make([]byte, 9<<20), 0600); !errors.Is(err, unix.ENOSPC) {
		t.Fatalf("expected a real full-volume failure, got %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(filler) })
}

func openDiskTestHost(t *testing.T, home, catalogURL string) *Host {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := modelcatalog.Open(modelcatalog.Options{Directory: filepath.Join(home, "catalog"), URL: catalogURL})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openTestHost(t, Options{Storage: store, Catalog: catalog})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	return core
}

func settleOnFullDisk(t *testing.T, stop bool) {
	home := t.TempDir()
	catalog := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(catalog.Close)
	ctx := t.Context()
	open := func() *Host { return openDiskTestHost(t, home, catalog.URL) }
	core := open()
	data, err := os.MkdirTemp(filepath.Join(os.TempDir(), "data"), "settlement-")
	if err != nil {
		t.Fatal(err)
	}
	if err := core.ChangeStorage(ctx, contracts.ChangeStorage{Path: data}); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = open()
	devices, err := remote.OpenDevices(core.storage.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := devices.Pair(code, "storage test")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := remote.NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	core.mu.Lock()
	session, err := core.journal.Create(contracts.CreateSession{Name: "settlement"}, "")
	if err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	id := session.ID
	core.journal.RecordInput(contracts.SendMessage{SessionID: id, Text: "save"}, model.Message{Role: "user", Text: "save", UserInput: true})
	runCtx, run, err := core.runtimeLocked(id).Begin(core.background)
	if err == nil {
		err = core.acceptExecutionLocked(&session, run, "request", false)
	}
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	current := turn{session: session, live: sessionModel{core: core, sessionID: id, run: run}}
	for _, event := range []agent.Event{agent.MessageStarted{}, agent.MessageDelta{Text: "final answer"}, agent.MessageEnded{}} {
		if err := core.applyAgentEvent(id, run.ID, event); err != nil {
			t.Fatal(err)
		}
	}
	if err := current.record(model.Message{Role: "assistant", Text: "final answer"}); err != nil {
		t.Fatal(err)
	}
	filler := filepath.Join(data, "filler")
	fillTestVolume(t, filler)
	core.wg.Go(func() { current.finish(runCtx, nil) })
	state := waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return s.Sessions[0].WaitingForStorage || runsFinished(s)
	}, id)
	if !state.Sessions[0].WaitingForStorage || state.Sessions[0].Status != contracts.Working || state.Runs[0].FinishedAt != nil {
		t.Fatalf("premature settlement: %+v", state.Runs)
	}
	remoteState, err := client.Snapshot(ctx, id)
	if err != nil || len(remoteState.Sessions) != 1 || !remoteState.Sessions[0].WaitingForStorage || remoteState.Sessions[0].Status != contracts.Working {
		t.Fatalf("remote client missed the storage wait: %v", err)
	}
	// A different volume can commit while this session waits. A stale retry
	// must not remove that later project from the index.
	workspace := t.TempDir()
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace}}); err != nil {
		t.Fatal(err)
	}
	want := contracts.RunStatusCompleted
	if stop {
		if err := client.StopMessage(ctx, contracts.StopMessage{SessionID: id, RunID: contracts.ActiveRunID(remoteState, id)}); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, core, id)
		want = contracts.RunStatusInterrupted
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filler); err != nil {
		t.Fatal(err)
	}
	waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return !s.Sessions[0].WaitingForStorage && runsFinished(s)
	}, id)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = open()
	state, err = core.Snapshot(ctx, id)
	if err != nil || len(state.Projects) != 1 || state.Projects[0].Path != workspace || len(state.Runs) != 1 || state.Runs[0].Status != want || state.Sessions[0].LastOutcome != want {
		t.Fatalf("failed to restore both commits: err=%v runs=%+v", err, state.Runs)
	}
	messages, err := json.Marshal(state.Messages[id])
	if err != nil || strings.Count(string(messages), "final answer") != 1 {
		t.Fatalf("final answer missing or duplicated: %v", err)
	}
}

func runOnFullDisk(t *testing.T, scenario string) {
	home, workspace := t.TempDir(), t.TempDir()
	stream := scenario == "stream" || scenario == "stop-stream"
	tool := scenario == "tool" || stream
	gate := filepath.Join(workspace, "gate")
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	started, reply := make(chan struct{}), make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.NotFound(w, r)
			return
		}
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-reply:
			case <-r.Context().Done():
				return
			}
			if tool {
				command := "printf x >> count; while test -e gate; do sleep 0.05; done; printf 'result-%s' 319"
				if stream {
					command = "printf '%0100000d' 1; printf x >> count; while test -e gate; do sleep 0.05; done; printf '%0120000d\\nresult-%s' 2 319"
				}
				args, _ := json.Marshal(map[string]string{"description": "Run once", "command": command})
				goalResponse(w, model.Chat, "", &model.Call{ID: "write-once", Name: "shell", Arguments: string(args)}, true)
				return
			}
		} else {
			body, err := io.ReadAll(r.Body)
			if err != nil || strings.Count(string(body), "result-319") != 1 {
				t.Errorf("expected one tool result in the next request, read error: %v", err)
			}
		}
		goalResponse(w, model.Chat, "reply-525", nil, true)
	}))
	t.Cleanup(provider.Close)
	open := func() *Host { return openDiskTestHost(t, home, provider.URL+"/catalog") }
	core := open()
	ctx := t.Context()
	if scenario == "index" {
		target := filepath.Join(os.TempDir(), "data", "conversations")
		if err := core.ChangeStorage(ctx, contracts.ChangeStorage{Path: target}); err != nil {
			t.Fatal(err)
		}
		if err := core.Close(); err != nil {
			t.Fatal(err)
		}
		core = open()
		if core.storage.Directory() != target || core.storage.ConfigDirectory() == target {
			t.Fatal("data and index were not separated")
		}
	}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "goal", Name: "Local", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "model"}},
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace}}); err != nil {
		t.Fatal(err)
	}
	input := "Run once"
	if scenario == "stop-goal" {
		input = "/goal " + input
	}
	sendGoal(t, core, input)
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("model not reached")
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("session unavailable: %v", err)
	}
	id := state.Sessions[0].ID
	if tool {
		close(reply)
		waitSubagentState(t, core, func(contracts.Snapshot) bool {
			data, _ := os.ReadFile(filepath.Join(workspace, "count"))
			return len(data) > 0
		}, id)
	}
	journal := filepath.Join(core.storage.Directory(), "sessions", id, "session.jsonl")
	before, err := os.Stat(journal)
	if err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(core.storage.Directory(), "logs", "model", "gcode.log")
	if scenario == "cleanup" {
		if err := os.MkdirAll(filepath.Dir(logFile), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(logFile, make([]byte, 1<<20), 0600); err != nil {
			t.Fatal(err)
		}
	}
	filler := filepath.Join(home, "filler")
	fillTestVolume(t, filler)
	if tool {
		if err := os.Remove(gate); err != nil {
			t.Fatal(err)
		}
	} else {
		close(reply)
	}
	state = waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return s.Sessions[0].WaitingForStorage || runsFinished(s)
	}, id)
	if !state.Sessions[0].WaitingForStorage || state.Sessions[0].StorageError != "" || state.Sessions[0].Status != contracts.Working || state.Runs[0].FinishedAt != nil || calls.Load() != 1 {
		t.Fatalf("run did not wait: %+v, calls=%d", state.Runs, calls.Load())
	}
	if scenario == "index" {
		after, err := os.Stat(journal)
		if err != nil || after.Size() <= before.Size() {
			t.Fatalf("expected an uncommitted journal suffix: %v", err)
		}
		waitSubagentState(t, core, func(s contracts.Snapshot) bool {
			info, err := os.Stat(journal)
			if !s.Sessions[0].WaitingForStorage || calls.Load() != 1 {
				t.Fatalf("retry lost the blocked request: %+v", s.Runs)
			}
			return err == nil && info.ModTime().After(after.ModTime())
		}, id)
	}
	if scenario == "cleanup" {
		waitIdle(t, core, id)
		if _, err := os.Stat(logFile); !os.IsNotExist(err) {
			t.Fatalf("expected log cleanup without manual intervention: %v", err)
		}
	}
	stop := scenario == "stop-goal" || scenario == "stop-stream"
	if stop {
		if err := core.StopMessage(ctx, contracts.StopMessage{SessionID: id, RunID: contracts.ActiveRunID(state, id)}); err != nil {
			t.Fatal(err)
		}
		state = waitIdle(t, core, id)
		if !state.Sessions[0].WaitingForStorage || scenario == "stop-goal" && state.Sessions[0].Goal.Status != contracts.GoalPaused || state.Runs[0].Status != contracts.RunStatusInterrupted {
			t.Fatalf("stop did not interrupt the goal while full: %+v %+v", state.Runs, state.Sessions[0].Goal)
		}
	}
	if scenario == "shutdown" {
		if err := core.Close(); !storage.IsDiskFull(err) {
			t.Fatalf("shutdown did not report pending data: %v", err)
		}
	}
	if err := os.Remove(filler); err != nil {
		t.Fatal(err)
	}
	if scenario != "shutdown" {
		waitSubagentState(t, core, func(s contracts.Snapshot) bool {
			return runsFinished(s) && !s.Sessions[0].WaitingForStorage
		}, id)
		if err := core.Close(); err != nil {
			t.Fatal(err)
		}
	}
	core = open()
	state, err = core.Snapshot(ctx, id)
	if err != nil || len(state.Runs) != 1 || state.Sessions[0].WaitingForStorage {
		t.Fatalf("reopen: %v, runs=%+v", err, state.Runs)
	}
	for _, path := range []string{journal, filepath.Join(core.storage.ConfigDirectory(), storage.IndexFile)} {
		data, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(data), "waitingForStorage") {
			t.Fatalf("transient waiting state persisted in %s: %v", path, err)
		}
	}
	wantCalls, wantStatus := int32(1), contracts.RunStatusCompleted
	if tool {
		if !stop {
			wantCalls++
		}
		if count, err := os.ReadFile(filepath.Join(workspace, "count")); err != nil || string(count) != "x" {
			t.Fatalf("tool effects: %q %v", count, err)
		}
	}
	if stream && !stop {
		files, err := filepath.Glob(filepath.Join(core.storage.Directory(), "sessions", id, "tool-results", "stream-*.txt"))
		if err != nil || len(files) != 1 {
			t.Fatalf("long output files=%v err=%v", files, err)
		}
		data, err := os.ReadFile(files[0])
		if err != nil || string(data) != strings.Repeat("0", 99999)+"1"+strings.Repeat("0", 119999)+"2\nresult-319" {
			t.Fatalf("long output duplicated or incomplete: bytes=%d err=%v", len(data), err)
		}
	}
	if stop || scenario == "shutdown" {
		wantStatus = contracts.RunStatusInterrupted
	} else {
		data, err := json.Marshal(state.Messages[id])
		if err != nil || strings.Count(string(data), "reply-525") != 1 {
			t.Fatalf("wanted exactly one durable reply: %v", err)
		}
	}
	if scenario != "shutdown" {
		metrics, err := core.ReadConversationMetrics(ctx, id)
		totals := metrics.Metrics[id].Summary.Totals
		if err != nil || totals.Requests != int(wantCalls) || totals.Input != int64(wantCalls)*5 || totals.Output != int64(wantCalls)*3 {
			t.Fatalf("request usage changed across retries: %+v %v", totals, err)
		}
	}
	if state.Runs[0].Status != wantStatus || calls.Load() != wantCalls || scenario == "stop-goal" && state.Sessions[0].Goal.Status != contracts.GoalPaused {
		t.Fatalf("reopened run: %+v, calls=%d", state.Runs, calls.Load())
	}
}

func backgroundOnFullDisk(t *testing.T, pause bool) {
	var calls atomic.Int32
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := stringMustRequest(t, r)
		switch calls.Add(1) {
		case 1:
			goalResponse(w, model.Chat, "", &model.Call{ID: "background", Name: "shell", Arguments: `{"command":"printf x >> count; while test -e gate; do sleep 0.05; done; printf 'completed-%s' 921","run_in_background":true}`}, true)
		case 2:
			goalResponse(w, model.Chat, "Waiting for the command.", nil, true)
		case 3:
			if strings.Count(body, "completed-921") != 1 {
				t.Error("missing or duplicate background result")
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "finish", Name: "update_goal", Arguments: `{"status":"complete"}`}, true)
		case 4:
			goalResponse(w, model.Chat, "Completed.", nil, true)
		default:
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	gate := filepath.Join(workspace, "gate")
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	sendGoal(t, core, "/goal Run one background command")
	summary, err := core.Snapshot(t.Context())
	if err != nil || len(summary.Sessions) != 1 {
		t.Fatalf("goal session unavailable: %v", err)
	}
	id := summary.Sessions[0].ID
	state := waitSubagentState(t, core, runsFinished, id)
	if !state.Sessions[0].Goal.Running() || calls.Load() != 2 {
		t.Fatalf("goal was not waiting: calls=%d, goal=%+v", calls.Load(), state.Sessions[0].Goal)
	}
	filler := filepath.Join(workspace, "fill")
	fillTestVolume(t, filler)
	if err := os.Remove(gate); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return s.Sessions[0].WaitingForStorage || s.Sessions[0].Status == contracts.Errored
	}, id)
	if !state.Sessions[0].WaitingForStorage || calls.Load() != 2 {
		t.Fatalf("completion failed: %+v", state.Runs)
	}
	want, count := contracts.GoalComplete, int32(4)
	if pause {
		if err := core.UpdateGoal(t.Context(), contracts.UpdateGoal{SessionID: id, ID: state.Sessions[0].Goal.ID, Action: contracts.GoalPause}); err != nil {
			t.Fatal(err)
		}
		want, count = contracts.GoalPaused, 2
	}
	if err := os.Remove(filler); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return !s.Sessions[0].WaitingForStorage && !s.Sessions[0].Goal.Running() && runsFinished(s)
	}, id)
	data, err := os.ReadFile(filepath.Join(workspace, "count"))
	if err != nil || string(data) != "x" || calls.Load() != count || state.Sessions[0].Goal.Status != want {
		t.Fatalf("unexpected resumption: effects=%q calls=%d status=%v err=%v", data, calls.Load(), state.Sessions[0].Goal.Status, err)
	}
}
