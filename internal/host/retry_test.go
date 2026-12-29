package host

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func waitForRetry(t *testing.T, core *Host, attempt int) contracts.Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	events, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range events {
		state, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(state.Sessions) > 0 {
			if retry := state.Sessions[0].ModelRetry; retry != nil && retry.Attempt == attempt {
				detail, err := core.Snapshot(ctx, state.Sessions[0].ID)
				if err != nil {
					t.Fatal(err)
				}
				return detail
			}
		}
	}
	t.Fatalf("did not observe retry %d", attempt)
	return contracts.Snapshot{}
}

func TestModelRetryBudgetSpansToolRoundsAndResetsForNewInput(t *testing.T) {
	var requests atomic.Int32
	core, dir := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		switch n {
		case 9, 18:
			goalResponse(w, model.Chat, "", &model.Call{ID: fmt.Sprintf("read-%d", n), Name: "read", Arguments: `{"path":"input.txt"}`}, true)
		case 28:
			goalResponse(w, model.Chat, "Done.", nil, true)
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
		}
	}))
	if err := os.WriteFile(filepath.Join(dir, "input.txt"), []byte("test input"), 0600); err != nil {
		t.Fatal(err)
	}
	sendGoal(t, core, "Read twice")
	state := waitSubagentState(t, core, runsFinished)
	id := state.Sessions[0].ID
	state, err := core.Snapshot(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 26 || len(state.Runs) != 1 || !strings.Contains(state.Runs[0].Error, "24 failures") || len(committedAttempts(t, core, id)) != 26 {
		t.Fatalf("24 failures across two completed tool calls: requests=%d runs=%+v", requests.Load(), state.Runs)
	}
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: id, Text: "New task"}); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, runsFinished, id)
	if requests.Load() != 28 || state.Sessions[0].ModelRetry != nil || len(committedAttempts(t, core, id)) != 28 {
		t.Fatalf("retry budget did not reset: requests=%d runs=%+v", requests.Load(), state.Runs)
	}
}

func TestModelRetryStopGoalDuringNetworkWait(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("expired dial reached provider")
	}))
	dialer := &net.Dialer{Deadline: time.Unix(1, 0)}
	core.client.HTTP.Transport.(*http.Transport).DialContext = dialer.DialContext
	core.client.RetryPolicy.BaseDelay = time.Minute
	sendGoal(t, core, "/goal Verify the project")
	state := waitForRetry(t, core, 1)
	session := state.Sessions[0]
	if session.Status != contracts.Working || !session.Goal.Running() || session.ModelRetry == nil || session.ModelRetry.Reason != model.RetryWaitingForNetwork {
		t.Fatalf("network wait lost active goal: %+v", session)
	}
	if err := core.StopMessage(t.Context(), contracts.StopMessage{SessionID: session.ID, RunID: contracts.ActiveRunID(state, session.ID)}); err != nil {
		t.Fatal(err)
	}
	state = waitIdle(t, core, session.ID)
	session = state.Sessions[0]
	if session.ModelRetry != nil || session.Goal.Status != contracts.GoalPaused || len(committedAttempts(t, core, session.ID)) != 1 {
		t.Fatalf("stopped goal retained retry or made another attempt: %+v", session)
	}
}

func TestModelRetryProjectionPreservesCompletedToolAndClearsOnSettlement(t *testing.T) {
	for _, cancelRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%v", cancelRun), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch n := calls.Add(1); n {
				case 1:
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"write-once\",\"function\":{\"name\":\"write\",\"arguments\":\"{\\\"path\\\":\\\"once.txt\\\",\\\"content\\\":\\\"written once\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
				case 2:
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"discarded partial\"}}],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":2}}\n\n")
				case 3:
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"discarded thought\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":9,\"completion_tokens\":3}}\n\ndata: [DONE]\n\n")
				case 4:
					w.Header().Set("Retry-After", "2")
					w.WriteHeader(http.StatusServiceUnavailable)
					fmt.Fprint(w, `{"error":{"type":"server_error"}}`)
				default:
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"recovered\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
				}
			}))
			defer server.Close()
			directory, workspace := t.TempDir(), t.TempDir()
			store, err := storage.Open(storage.Options{Directory: directory})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openTestHost(t, Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			defer core.Close()
			ctx := t.Context()
			for _, command := range []contracts.Operation{
				contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{
					ID: "p", Name: "Fixture", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "m"}},
				}}},
				contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Retry"}},
			} {
				if err := command.Apply(ctx, core); err != nil {
					t.Fatal(err)
				}
			}
			state, _ := core.Snapshot(ctx)
			if err := core.SendMessage(ctx, contracts.SendMessage{
				ProjectID: state.Projects[0].ID, ModelID: "p/m", Text: "write once then finish",
			}); err != nil {
				t.Fatal(err)
			}
			state = waitForRetry(t, core, 3)
			session := state.Sessions[0]
			if session.Status != contracts.Working || session.ModelRetry == nil || session.ModelRetry.Attempt != 3 ||
				session.ModelRetry.MaxRetries != model.DefaultMaxRetries || session.ModelRetry.HTTPStatus != 503 || calls.Load() != 4 {
				t.Fatalf("wrong retry projection: %+v calls=%d", session, calls.Load())
			}
			session.ModelRetry.Attempt = 999
			fresh, _ := core.Snapshot(ctx, session.ID)
			if fresh.Sessions[0].ModelRetry.Attempt != 3 {
				t.Fatal("snapshot consumer mutated active retry")
			}
			// Retry is live state for desktop/remote clients, never saved progress.
			index, err := os.ReadFile(filepath.Join(directory, "index.json"))
			if err != nil || bytes.Contains(index, []byte(`"modelRetry"`)) {
				t.Fatalf("retry leaked into persistent index: %v", err)
			}
			if cancelRun {
				if err := core.StopMessage(ctx, contracts.StopMessage{SessionID: session.ID, RunID: contracts.ActiveRunID(state, session.ID)}); err != nil {
					t.Fatal(err)
				}
			}
			state = waitIdle(t, core, session.ID)
			wantCalls, wantOutcome := int32(5), "completed"
			if cancelRun {
				wantCalls, wantOutcome = 4, "interrupted"
			}
			attempts := committedAttempts(t, core, session.ID)
			if calls.Load() != wantCalls || state.Sessions[0].ModelRetry != nil ||
				len(attempts) != int(wantCalls) || state.Runs[0].Status != wantOutcome {
				t.Fatalf("settlement replayed work or lost attempts: calls=%d session=%+v requests=%d runs=%+v",
					calls.Load(), state.Sessions[0], len(attempts), state.Runs)
			}
			if attempts[1].Usage.Input != 7 || attempts[1].Usage.Output != 2 {
				t.Fatal("discarded partial response lost reported usage")
			}
			if attempts[2].Usage.Input != 9 || attempts[2].Usage.Output != 3 {
				t.Fatal("discarded reasoning lost reported usage")
			}
			toolCount := 0
			for _, message := range state.Messages[session.ID] {
				for _, block := range message.Blocks {
					if block.Text == "discarded partial" || block.Text == "discarded thought" {
						t.Fatal("incomplete response survived retry")
					}
					if block.Tool != nil && block.Tool.Name == "write" {
						toolCount++
					}
				}
			}
			if content, err := os.ReadFile(filepath.Join(workspace, "once.txt")); err != nil || string(content) != "written once" || toolCount != 1 {
				t.Fatalf("completed tool was lost: %q count=%d err=%v", content, toolCount, err)
			}
		})
	}
}
