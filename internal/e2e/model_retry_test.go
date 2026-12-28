//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/storage"
)

// Exercises the production retry timer and native UI using an isolated local
// HTTP fixture. A zero Retry-After must still respect the local backoff.
func TestDesktopLocalModelRetry(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			var calls atomic.Int32
			started := make(chan int32, 8)
			advance := make(chan struct{}, 8)
			shutdown := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempt := calls.Add(1)
				started <- attempt
				select {
				case <-advance:
				case <-r.Context().Done():
					return
				case <-shutdown:
					return
				}
				if attempt <= model.DefaultMaxRetries {
					w.Header().Set("Retry-After", "0")
					w.WriteHeader(http.StatusServiceUnavailable)
					fmt.Fprint(w, `{"error":{"type":"server_error","message":"fixture busy"}}`)
					return
				}
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"RETRY_RECOVERED\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()
			defer close(shutdown)
			data := filepath.Join(artifacts, "data")
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionCore(t, host.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			for _, command := range []contracts.Operation{
				contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{
					ID: "retry", Name: "Local retry fixture", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "test"}},
				}}},
				contracts.CreateSession{Name: "Retry fixture"},
			} {
				if err := command.Apply(t.Context(), core); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, _ := core.Snapshot(t.Context())
			sessionID := snapshot.Sessions[0].ID
			modelID := "retry/test"
			if err := core.UpdateSession(t.Context(), contracts.UpdateSession{ID: sessionID, ModelID: &modelID}); err != nil {
				t.Fatal(err)
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			app := startApp(t, binary, artifacts, "retry", data, "--local", "--appearance", appearance, "--language", "zh-CN", "--width", "900", "--height", "600")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+sessionID, "press", "")
			app.waitKey("titlebar-session-info")
			app.act("input", "focus", "")
			app.act("input", "setValue", "retry this request")
			app.await("composer draft is committed", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				input, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if input.Value != "retry this request" {
					return fmt.Errorf("draft=%q", input.Value)
				}
				return nil
			})
			app.act("send", "press", "")
			waitAttempt := func(attempt int32) {
				t.Helper()
				timeout := stateTimeout
				if attempt > 1 {
					timeout += model.DefaultRetryPolicy().MaxDelay
				}
				select {
				case actual := <-started:
					if actual != attempt {
						t.Fatalf("unexpected attempt %d, want %d", actual, attempt)
					}
				case <-time.After(timeout):
					t.Fatalf("physical request %d did not start", attempt)
				}
			}
			for attempt := int32(1); attempt <= 4; attempt++ {
				waitAttempt(attempt)
				if attempt < 4 {
					tree, err := app.client.tree()
					if err != nil {
						t.Fatal(err)
					}
					if _, err := tree.findKey("model-retry:" + sessionID); err == nil {
						t.Fatal("retry counter appeared before third retry")
					}
					advance <- struct{}{}
				}
			}
			movePointer := func(x, y float64) {
				t.Helper()
				if err := app.client.call("input", map[string]any{"events": []map[string]any{{
					"type": "pointerMove", "x": x, "y": y,
				}}}, nil); err != nil {
					t.Fatal(err)
				}
			}
			// Enter the rendered status from outside so an inherited pointer
			// position and the trailer's opening frame cannot start the hover.
			movePointer(1, 1)
			if err := app.client.call("idle", map[string]int{"timeout": 2000}, nil); err != nil {
				t.Fatal(err)
			}
			status := app.waitKey("model-retry:" + sessionID)
			want := fmt.Sprintf("重新连接中... 3/%d", model.DefaultMaxRetries)
			if status.Label != want {
				t.Fatalf("incorrect retry caption: %+v", status)
			}
			app.await("HTTP retry tooltip", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				for _, node := range tree.Nodes {
					if node.Label == want+", HTTP 503" && tree.isTooltipText(node) {
						return nil
					}
				}
				status, err := tree.findKey("model-retry:" + sessionID)
				if err != nil {
					return err
				}
				// The runner can receive a real desktop mouse move while
				// waiting. Keep the pointer on the currently rendered label.
				movePointer(status.Bounds.X+status.Bounds.Width/2, status.Bounds.Y+status.Bounds.Height/2)
				return fmt.Errorf("retry tooltip missing")
			})
			app.capture("third-retry")
			cancelRun := appearance == "dark"
			wantCalls := int32(4)
			if cancelRun {
				app.act("send", "press", "") // Empty composer exposes Stop response.
			} else {
				for wantCalls < model.DefaultMaxRetries+1 {
					advance <- struct{}{}
					wantCalls++
					waitAttempt(wantCalls)
				}
				app.await("last retry before recovery", func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					status, err := tree.findKey("model-retry:" + sessionID)
					if err != nil {
						return err
					}
					if status.Label != "重新连接中... 10/10" {
						return fmt.Errorf("last retry caption: %q", status.Label)
					}
					return nil
				})
				app.capture("last-retry")
				advance <- struct{}{}
			}
			app.await("retry clears when the run settles", func() error {
				state, attempts, err := readCommittedProfile(data)
				if err != nil {
					return err
				}
				if state.Sessions[0].Status != contracts.Idle || len(attempts[sessionID]) != int(wantCalls) {
					return fmt.Errorf("run still active or accounting incomplete")
				}
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("model-retry:" + sessionID); err == nil {
					return fmt.Errorf("retry status remains visible")
				}
				outcome := "completed"
				if cancelRun {
					outcome = "interrupted"
				}
				if state.Runs[0].Status != outcome || calls.Load() != wantCalls {
					return fmt.Errorf("outcome=%s calls=%d", state.Runs[0].Status, calls.Load())
				}
				if !cancelRun && !activityTreeContains(tree, "RETRY_RECOVERED") {
					return fmt.Errorf("recovered response missing")
				}
				return nil
			})
			app.capture("settled")
		})
	}
}
