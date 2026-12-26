//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalAutomations(t *testing.T) {
	binary, artifacts := testPaths(t)
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			if os.Getenv("GCODE_E2E_HEADLESS") == "1" {
				t.Parallel()
			}
			served := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case served <- struct{}{}:
				default:
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Automation native proof\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()
			data := filepath.Join(artifacts, theme, "data")
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionCore(t, host.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			if err = core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "native-scheduler", Name: "Local fixture", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "model"}}}}}); err != nil {
				t.Fatal(err)
			}
			if err = core.Close(); err != nil {
				t.Fatal(err)
			}
			language := "en"
			scheduleLabel := "Fixed interval"
			if theme == "dark" {
				language = "zh-CN"
				scheduleLabel = "固定间隔"
			}
			app := startApp(t, binary, artifacts, theme+"-native", data, "--local", "--appearance", theme, "--language", language)
			app.act("back-to-conversations", "press", "")
			create := app.waitKey("sidebar-new-conversation")
			entry := app.waitKey("sidebar-automations")
			if entry.Bounds.Y < create.Bounds.Y+create.Bounds.Height {
				t.Fatal("automation entry is not below new conversation")
			}
			app.capture("sidebar-entry")
			app.act("sidebar-automations", "press", "")
			app.act("automation-new", "press", "")
			app.act("automation-name", "setValue", "Native scheduled review")
			app.act("automation-prompt", "setValue", "Reply with Automation native proof")
			app.act("automation-mode", "press", "")
			app.pressLabel(scheduleLabel)
			app.act("automation-step", "press", "")
			app.pressLabel(i18n.Duration(language, 60_000))
			app.capture("automation-form")
			app.act("automation-save", "press", "")
			runKey := app.awaitKeyPrefix("automation-toggle-")
			app.await("saved minute schedule", func() error {
				state, err := readCommittedSnapshot(data)
				if err != nil {
					return err
				}
				if len(state.Automations) != 1 || state.Automations[0].Cron != "*/1 * * * *" || !state.Automations[0].Enabled {
					return fmt.Errorf("saved automation=%+v", state.Automations)
				}
				return nil
			})
			select {
			case <-served:
			case <-app.done:
				t.Fatal("desktop exited while waiting for the scheduled conversation")
			case <-time.After(75 * time.Second):
				t.Fatal("the first scheduled minute did not start a conversation")
			}
			app.await("scheduled conversation and reply committed", func() error {
				state, err := readCommittedSnapshot(data)
				if err != nil {
					return err
				}
				if len(state.Automations) != 1 || len(state.Sessions) != 1 || state.Sessions[0].LastOutcome != contracts.RunStatusCompleted || state.Sessions[0].ID != state.Automations[0].LastSessionID {
					return fmt.Errorf("jobs=%+v sessions=%+v", state.Automations, state.Sessions)
				}
				messages := state.Messages[state.Sessions[0].ID]
				if len(messages) < 2 || contracts.MessageText(messages[len(messages)-1]) != "Automation native proof" {
					return fmt.Errorf("scheduled reply missing from %d messages", len(messages))
				}
				return nil
			})
			app.awaitKeyPrefix("automation-session-")
			app.capture("automation-completed")
			app.act("automation-filter-paused", "press", "")
			app.await("the paused filter hides the enabled automation", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey(runKey); err == nil {
					return fmt.Errorf("the enabled automation is still shown")
				}
				return nil
			})
			app.capture("automation-paused-empty")
			if !app.waitKey("automation-filter-paused").checked() {
				t.Error("the paused filter does not expose its active state")
			}
			tree, err := app.client.tree()
			if err != nil {
				t.Fatal(err)
			}
			emptyLabel := "No paused automations"
			if language == "zh-CN" {
				emptyLabel = "暂无已暂停的自动化"
			}
			if !activityTreeContains(tree, emptyLabel) {
				t.Errorf("the empty state did not identify the filter: %q", emptyLabel)
			}
			app.act("automation-filter-active", "press", "")
			app.waitKey(runKey)
			app.capture("automation-active-results")
			app.stop()
		})
	}
}
