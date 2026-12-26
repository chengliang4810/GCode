//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/diagnostics"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalModelRequests(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			width, language := "900", "zh-CN"
			if mode == "dark" {
				width, language = "1280", "en"
			}
			app := startApp(t, binary, artifacts, "setup", data, "--local", "--appearance", mode, "--language", language, "--width", width, "--height", "750")
			app.waitChecked("Detailed diagnostics", false)
			app.act("settings-model-requests", "press", "")
			app.await("empty request list", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("model-request-open-0"); err == nil {
					return fmt.Errorf("unexpected recorded request before enabling diagnostics")
				}
				if notice, err := tree.findKey("model-requests-space"); err == nil && notice.Label != "" {
					t.Log(notice.Label)
					return nil
				}
				_, err = tree.findKey("model-requests-empty")
				return err
			})
			app.act("dialog-close", "press", "")
			app.act("Detailed diagnostics", "press", "")
			app.await("diagnostics enabled", func() error {
				state, err := readCommittedSnapshot(data)
				if err != nil {
					return err
				}
				if !state.Settings.General.RecordModelWire {
					return fmt.Errorf("not saved")
				}
				return nil
			})
			app.stop()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Done"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2000,"completion_tokens":23,"prompt_tokens_details":{"cached_tokens":500}}}

data: [DONE]

`)
			}))
			defer server.Close()
			workspace := filepath.Join(artifacts, "workspace")
			if err := os.MkdirAll(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(workspace, "AGENTS.md"), []byte("Build the app and run checks."), 0600); err != nil {
				t.Fatal(err)
			}
			pages, last, first := 2, "requests-next", "requests-prev"
			if mode == "light" {
				pages, last, first = 3, "requests-last", "requests-first"
			}
			steps := (pages - 1) * diagnostics.RequestsPerPage
			var oldest string
			if !t.Run("capture", func(t *testing.T) {
				t.Setenv("HOME", artifacts)
				t.Setenv("USERPROFILE", artifacts)
				store, err := storage.Open(storage.Options{Directory: data})
				if err != nil {
					t.Fatal(err)
				}
				defer store.Close()
				core, err := openExecutionCore(t, host.Options{Storage: store})
				if err != nil {
					t.Fatal(err)
				}
				defer core.Close()
				execute(t, core, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "local", Name: "Local", BaseURL: server.URL, Protocol: model.Chat, Models: []model.Model{{ID: "assistant"}}}}})
				execute(t, core, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace}})
				execute(t, core, contracts.CreateSession{ProjectID: snapshot(t, core).Projects[0].ID, Name: "Inspect model requests"})
				id := snapshot(t, core).Sessions[0].ID
				sendTurn(t, core, id, "local/assistant", "Check the project.")
				list, err := core.ListModelRequests(t.Context(), diagnostics.RequestQuery{})
				if err != nil || len(list.Records) != 1 {
					t.Fatalf("first capture: %d, disk %q: %v", len(list.Records), list.Disk, err)
				}
				oldest = filepath.Join(data, "model-wire", list.Records[0].ID)
				raw, err := core.ReadModelRequest(t.Context(), list.Records[0].ID, diagnostics.Raw)
				if err != nil {
					t.Fatal(err)
				}
				metadata, err := json.Marshal(list.Records[0])
				if err != nil {
					t.Fatal(err)
				}
				sendTurn(t, core, id, "local/assistant", "Review the oldest retained request.")
				// Fill the intervening rows with an actual capture. Both opened rows come from live turns.
				for i := range steps - 1 {
					if err := store.SaveModelCapture(diagnostics.Capture{
						RequestID: "page", Attempt: i + 1, Request: []byte(raw), Metadata: metadata,
					}); err != nil {
						t.Fatal(err)
					}
				}
				sendTurn(t, core, id, "local/assistant", "Review this module. token=sample-credential "+strings.Repeat("检查文本 ", 520))
			}) {
				return
			}
			expired := time.Now().Add(-25 * time.Hour)
			if err := os.Chtimes(oldest, expired, expired); err != nil {
				t.Fatal(err)
			}
			app = startApp(t, binary, artifacts, "inspect", data, "--local", "--appearance", mode, "--language", language, "--width", width, "--height", "750")
			app.waitChecked("Detailed diagnostics", true)
			app.await("expired capture removed on startup", func() error {
				if _, err := os.Lstat(oldest); !os.IsNotExist(err) {
					return fmt.Errorf("expired capture still present: %v", err)
				}
				entries, err := os.ReadDir(filepath.Join(data, "model-wire"))
				if err != nil || len(entries) != steps+1 {
					return fmt.Errorf("remaining captures: %d %v", len(entries), err)
				}
				return nil
			})
			app.act("settings-model-requests", "press", "")
			app.waitKey("model-request-open-0")
			app.captureAfterIdle("list")
			app.act(last, "press", "")
			app.await("oldest request page", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				marker, err := tree.findKey("requests-page")
				if err != nil {
					return err
				}
				if marker.Label != fmt.Sprintf("%d / %d", pages, pages) {
					return fmt.Errorf("page %q", marker.Label)
				}
				return nil
			})
			app.waitKey("model-request-open-0")
			app.captureAfterIdle("oldest")
			app.act("model-request-open-0", "press", "")
			app.act("request-tab-Raw request", "press", "")
			app.waitKey("request-content")
			app.act("requests-back", "press", "")
			app.act(first, "press", "")
			app.waitKey("model-request-open-0")
			app.act("model-request-open-0", "press", "")
			if rate := app.waitKey("request-cache-rate"); !strings.Contains(rate.Label, "25.0%") {
				t.Fatalf("cache rate %q", rate.Label)
			}
			app.waitKey("request-part-project")
			app.captureAfterIdle("overview")
			for _, tab := range []string{"System prompt", "Tool definitions", "Message history", "Raw request"} {
				app.act("request-tab-"+tab, "press", "")
				app.waitKey("request-content")
				app.captureAfterIdle(tab)
				if tab == "Message history" {
					app.act("request-next", "press", "")
					app.waitKey("request-prev")
					app.act("request-prev", "press", "")
				}
			}
			app.act("requests-back", "press", "")
			app.waitKey("model-request-open-0")
			app.act("dialog-close", "press", "")
			app.waitKey("settings-model-requests")
		})
	}
}
