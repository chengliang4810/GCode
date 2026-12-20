package host

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
				return state
			}
		}
	}
	t.Fatalf("did not observe retry %d", attempt)
	return contracts.Snapshot{}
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
				case 3, 4:
					if n == 4 {
						w.Header().Set("Retry-After", "2")
					}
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
			state, _ = core.Snapshot(ctx, session.ID)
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
				if err := core.StopMessage(ctx, contracts.StopMessage{SessionID: session.ID}); err != nil {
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
			toolCount := 0
			for _, message := range state.Messages[session.ID] {
				for _, block := range message.Blocks {
					if block.Text == "discarded partial" {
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
