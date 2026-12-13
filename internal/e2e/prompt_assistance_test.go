//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalPromptAssistanceAndGuide(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			language := "en"
			if appearance == "dark" {
				language = "zh-CN"
			}
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
				text := "Reply from the fixture"
				var delta any
				stop := "stop"
				switch {
				case strings.Contains(string(raw), "provide_prompt_suggestions"):
					delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "suggest", "type": "function", "function": map[string]string{"name": "provide_prompt_suggestions", "arguments": `{"suggestions":["Preview it","Run checks","Show changes"]}`}}}}
					stop = "tool_calls"
				case strings.Contains(string(raw), "Rewrite the draft"):
					text = "Explain the changes and show one example."
				}
				if delta == nil {
					delta = map[string]string{"content": text}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				event, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": stop}}})
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", event)
			}))
			defer server.Close()
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionFixture(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(artifacts, "project")
			if err := os.MkdirAll(project, 0700); err != nil {
				t.Fatal(err)
			}
			provider := model.Provider{ID: "assist", Name: "Local fixture", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "text"}}}
			for _, cmd := range []contracts.Command{
				{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: provider}},
				{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: project, Name: "Example"}},
			} {
				if err := core.Execute(context.Background(), cmd); err != nil {
					t.Fatal(err)
				}
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			app := launchApp(t, binary, artifacts, "first-use", data, "guide-next", nil, "--local", "--appearance", appearance, "--language", language, "--width", "900", "--height", "640")
			app.capture("language-and-appearance")
			app.act("guide-next", "press", "")
			if runtime.GOOS == "darwin" {
				app.act("guide-next", "press", "")
			}
			app.act("guide-back", "press", "")
			app.act("guide-next", "press", "")
			app.waitKey("guide-finish")
			app.capture("welcome")
			app.act("guide-finish", "press", "")
			app.await("local guide marker", func() error { _, err := os.Stat(filepath.Join(data, "desktop-guide-completed")); return err })
			app.act("start-app-guide", "press", "")
			app.act("guide-skip", "press", "")
			app.act("Input prediction", "press", "")
			app.waitChecked("Input prediction", true)
			app.act("back-to-conversations", "press", "")
			waitDraft := func(app *nativeApp, want string) {
				app.await("draft "+want, func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					node, err := tree.findKey("input")
					if err != nil {
						return err
					}
					if node.Value != want {
						return fmt.Errorf("draft is %q", node.Value)
					}
					return nil
				})
			}
			app.act("input", "setValue", "explain changes")
			app.act("optimize-prompt", "press", "")
			waitDraft(app, "Explain the changes and show one example.")
			app.act("send", "press", "")
			app.waitKey("prompt-suggestion:0")
			waitDraft(app, "")
			app.capture("follow-up-suggestions")
			app.act("input", "setValue", "Keep this draft")
			app.act("prompt-suggestion:0", "press", "")
			waitDraft(app, "Keep this draft")
			app.await("independent follow-up sent once", func() error {
				state, err := readFixtureSnapshot(data)
				if err != nil {
					return err
				}
				for _, msgs := range state.Messages {
					var users []string
					for _, m := range msgs {
						if m.Role == "user" {
							users = append(users, contracts.MessageText(m))
						}
					}
					if len(users) == 2 && users[1] == "Run checks" {
						return nil
					}
				}
				return fmt.Errorf("waiting for the follow-up")
			})
			app.stop()
			reopened := launchApp(t, binary, artifacts, "restart", data, "start-app-guide", nil, "--local", "--appearance", appearance, "--language", language, "--width", "900", "--height", "600")
			reopened.waitChecked("Input prediction", true)
			tree, err := reopened.client.tree()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tree.findKey("guide-next"); err == nil {
				t.Fatal("automatic guide reopened after completion")
			}
			reopened.act("prompt-optimizer-settings", "press", "")
			reopened.act("count-2", "press", "")
			reopened.act("choose-direction", "press", "")
			reopened.waitKey("add-direction")
			reopened.capture("optimizer-settings")
			reopened.act("save-optimizer-settings", "press", "")
			reopened.act("back-to-conversations", "press", "")
			reopened.act("input", "setValue", "make this precise")
			reopened.act("optimize-prompt", "press", "")
			reopened.act("preset-1", "press", "")
			reopened.act("generate-rewrites", "press", "")
			reopened.act("rewrite-1", "press", "")
			reopened.capture("choose-rewrite")
			reopened.act("use-rewrite", "press", "")
			waitDraft(reopened, "Explain the changes and show one example.")
		})
	}
}
