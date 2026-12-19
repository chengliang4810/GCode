package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"gcode/internal/agent"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

// A stop request must be visible in the run record before the run settles, and
// the reason must survive settlement so a user stop stays distinguishable from
// every other cancellation. These tests hold a tool batch open so the transient
// stopping status is observable instead of racing settlement.

func runFor(state contracts.Snapshot, sessionID string) *contracts.Run {
	for i := range state.Runs {
		if state.Runs[i].SessionID == sessionID {
			return &state.Runs[i]
		}
	}
	return nil
}

// waitRunSettled reads snapshots until the session's run reports a finish time.
// Subscriber events are unusable here: a stopping run is not running, so an
// event-driven idle wait would return before settlement.
func waitRunSettled(t *testing.T, core *Engine, sessionID string) contracts.Snapshot {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		state, err := core.Snapshot(context.Background(), sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if run := runFor(state, sessionID); run != nil && run.FinishedAt != nil {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not settle: %+v", state.Runs)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func startBlockingShell(t *testing.T) (*Engine, string) {
	t.Helper()
	cmd := "echo running > started; sleep 15"
	if agent.DefaultShell() == "powershell" {
		cmd = "Set-Content -LiteralPath started -Value running; Start-Sleep -Seconds 15"
	}
	args, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = stringMustRequest(t, r)
		goalResponse(w, model.Chat, "", &model.Call{ID: "stop-probe", Name: "shell", Arguments: string(args)}, true)
	}))
	sendGoal(t, core, "Test task cancellation")
	state, _ := core.Snapshot(t.Context())
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := os.Stat(filepath.Join(workspace, "started")); err == nil && info.Size() > 0 {
			return core, state.Sessions[0].ID
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("shell did not create its marker")
	return nil, ""
}

func TestStopSemanticsUserStopPublishesStoppingThenInterrupted(t *testing.T) {
	core, sid := startBlockingShell(t)
	ctx := context.Background()
	state, err := core.Snapshot(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if run := runFor(state, sid); run == nil || run.Status != contracts.RunStatusRunning {
		t.Fatalf("run before stop = %+v", state.Runs)
	}
	events, err := core.Subscribe(t.Context(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.StopMessage(ctx, contracts.StopMessage{SessionID: sid}); err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	var view contracts.Snapshot
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("subscription closed")
			}
			if ev.Snapshot != nil {
				view = *ev.Snapshot
			}
			if ev.Patch != nil {
				if _, err := contracts.ApplyPatch(&view, *ev.Patch); err != nil {
					t.Fatal(err)
				}
			}
			if ev.Kind != "run.stopping" {
				continue
			}
			run := runFor(view, sid)
			if run == nil || run.Status != contracts.RunStatusStopping || run.FinishReason != contracts.FinishReasonUserStop {
				t.Fatalf("stop event missing stopping status: %v", run)
			}
		case <-timer.C:
			t.Fatal("no stop event")
		}
		break
	}
	state = waitRunSettled(t, core, sid)
	run := runFor(state, sid)
	if run == nil || run.Status != contracts.RunStatusInterrupted || run.FinishReason != contracts.FinishReasonUserStop {
		t.Fatalf("run after stop = %+v, want interrupted/userStop", state.Runs)
	}
	for _, session := range state.Sessions {
		if session.ID == sid && session.LastOutcome != "interrupted" {
			t.Fatalf("session outcome = %q, want interrupted", session.LastOutcome)
		}
	}
}

func TestStopSemanticsOtherCancellationRecordsCanceled(t *testing.T) {
	core, sid := startBlockingShell(t)
	ctx := context.Background()
	// Archiving cancels the live run without a user stop request.
	if err := core.ArchiveSession(ctx, contracts.ArchiveSession{ID: sid, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	state := waitRunSettled(t, core, sid)
	run := runFor(state, sid)
	if run == nil || run.Status != contracts.RunStatusInterrupted || run.FinishReason != contracts.FinishReasonCanceled {
		t.Fatalf("run after archive = %+v, want interrupted/canceled", state.Runs)
	}
}

func TestStopSemanticsCompletionRecordsStop(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sendSSE(w, map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "完成"}, "finish_reason": "stop"}}})
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer fixture.Close()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	config := model.Provider{ID: "p", Name: "P", Protocol: model.Chat, BaseURL: fixture.URL, Models: []model.Model{{ID: "m"}}}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}}); err != nil {
		t.Fatal(err)
	}
	if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{Text: "hello", ModelID: "p/m"}}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Sessions) != 1 {
		t.Fatalf("sessions = %+v", state.Sessions)
	}
	state = waitRunSettled(t, core, state.Sessions[0].ID)
	run := runFor(state, state.Sessions[0].ID)
	if run == nil || run.Status != contracts.RunStatusCompleted || run.FinishReason != contracts.FinishReasonStop {
		t.Fatalf("completed run = %+v, want completed/stop", state.Runs)
	}
}
