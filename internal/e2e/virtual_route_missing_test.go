//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalMissingVirtualRoutePreservesDraft(t *testing.T) {
	for _, tc := range []struct{ theme, width string }{{"light", "1180"}, {"dark", "900"}} {
		t.Run(tc.theme, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"已有的会话记录\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer fixture.Close()
			directory := filepath.Join(artifacts, "profile")
			sessionID := missingRouteConversation(t, directory, fixture.URL)
			app := startAppReady(t, binary, artifacts, "missing-route", directory, "input", "--local", "--route", "chat/"+sessionID,
				"--language", "zh-CN", "--appearance", tc.theme, "--width", tc.width, "--height", "760")
			app.await("model selector visibly prompts as the conversation opens", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("composer-greeting"); err == nil {
					return fmt.Errorf("new conversation layout is still visible in the restored conversation")
				}
				trigger, err := tree.findKey("model-trigger")
				if err != nil || !strings.Contains(trigger.Label+trigger.Value, "请选择模型") {
					return fmt.Errorf("unexpected selector: %s %s: %v", trigger.Label, trigger.Value, err)
				}
				return nil
			})
			app.act("input", "setValue", "保留这条草稿")
			app.await("send is disabled with a draft and no model", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				send, err := tree.findKey("send")
				if err != nil || !slices.Contains(send.States, "disabled") {
					return fmt.Errorf("send is still available: %+v %v", send, err)
				}
				return nil
			})
			app.capture("draft-before-model-selection")
			app.act("model-trigger", "press", "")
			app.act("model-provider:fixture", "press", "")
			app.act("model-choice:fixture/available", "press", "")
			app.await("model selection enables send and keeps the draft", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				input, inputErr := tree.findKey("input")
				send, sendErr := tree.findKey("send")
				if inputErr != nil || sendErr != nil || !strings.Contains(input.Value, "保留这条草稿") || slices.Contains(send.States, "disabled") {
					return fmt.Errorf("draft or send state changed: value=%q states=%v", input.Value, send.States)
				}
				return nil
			})
			app.capture("draft-after-model-selection")
		})
	}
}

func missingRouteConversation(t *testing.T, directory, providerURL string) string {
	t.Helper()
	store, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	execute := func(command contracts.Command) {
		t.Helper()
		if err := core.Execute(t.Context(), command); err != nil {
			t.Fatal(err)
		}
	}
	execute(contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "fixture", Name: "本地验证模型", BaseURL: providerURL, Protocol: model.Chat,
		Models: []model.Model{{ID: "available"}},
	}}})
	route := contracts.VirtualRoute{ID: "removed", Name: "已删除路由", Members: []contracts.VirtualRouteMember{{ModelID: "fixture/available"}}}
	execute(contracts.Command{Kind: "virtualRoute.save", VirtualRoute: &route})
	execute(contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{ModelID: route.ModelKey(), Text: "保留历史"}})
	var sessionID string
	for deadline := time.Now().Add(stateTimeout); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		state, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(state.Sessions) == 1 && state.Sessions[0].LastOutcome == "completed" {
			sessionID = state.Sessions[0].ID
			break
		}
	}
	if sessionID == "" {
		t.Fatal("fixture did not finish its initial routed message")
	}
	execute(contracts.Command{Kind: "virtualRoute.delete", ID: route.ID})
	return sessionID
}
