//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalFileSubagentModelOverride(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := fileSubagentModelFixture(t, artifacts)
			file := filepath.Join(data, "agents", "reviewer.md")
			source := "---\nname: reviewer\ndescription: Review the requested changes.\nmodel: local/Qwen3.5\n---\nReview the fixture.\n"
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			app := startAppReady(t, binary, artifacts, "file-model", data, "settings-nav-Subagents", "--local",
				"--route", "settings/Subagents", "--language", "zh-CN", "--appearance", theme, "--width", "900", "--height", "920")
			app.act("resource-search-Subagents", "setValue", "reviewer")
			app.waitKey("file-subagent-edit:reviewer")
			awaitText := func(want string) {
				t.Helper()
				app.await(want, func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					for _, node := range tree.Nodes {
						if strings.Contains(node.Label+node.Value, want) {
							return nil
						}
					}
					return fmt.Errorf("missing %q from Settings", want)
				})
			}
			app.act("file-subagent-edit:reviewer", "press", "")
			app.waitKey("file-subagent-save")
			awaitText("Qwen3.5")
			app.await("the file model is resolved", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				model, err := tree.findKey("file-subagent-editor-effective-model")
				if err != nil || !strings.Contains(model.Label+model.Value, "Qwen3.5") {
					return fmt.Errorf("resolved file label: %+v %v", model, err)
				}
				return nil
			})
			captureFileSubagentModel(app, "file-model-default")
			app.act("settings-model-trigger", "press", "")
			app.act("model-special:inherit", "press", "")
			app.act("file-subagent-save", "press", "")
			app.await("the Settings override explicitly inherits", func() error {
				_, state, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				for _, profile := range state.Settings.Subagents {
					if profile.ID == "reviewer" && profile.ModelSet && profile.Model == nil {
						return nil
					}
				}
				return fmt.Errorf("missing an explicit inherit override")
			})
			captureFileSubagentModel(app, "file-model-settings-inherit")
			app.act("file-subagent-edit:reviewer", "press", "")
			app.act("settings-model-trigger", "press", "")
			app.act("model-provider:team", "press", "")
			app.act("model-choice:team/GPT-5.4", "press", "")
			app.act("file-subagent-save", "press", "")
			app.await("the configured provider model is saved for the file agent", func() error {
				_, state, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				for _, profile := range state.Settings.Subagents {
					if profile.ID == "reviewer" && profile.Model != nil && profile.Model.ModelID == "team/GPT-5.4" {
						return nil
					}
				}
				return fmt.Errorf("missing configured model override")
			})
			app.act("file-subagent-edit:reviewer", "press", "")
			app.act("settings-model-trigger", "press", "")
			app.act("model-special:", "press", "")
			app.act("file-subagent-save", "press", "")
			app.await("the file model is active again", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				label, err := tree.findKey("file-subagent-model-label:reviewer")
				if err != nil || label.Label != "Qwen3.5" {
					return fmt.Errorf("file default did not return: %+v %v", label, err)
				}
				return nil
			})
			original, err := os.ReadFile(file)
			if err != nil || string(original) != source {
				t.Fatalf("file-backed profile changed while saving Settings: %v", err)
			}
		})
	}
}

func fileSubagentModelFixture(t *testing.T, artifacts string) string {
	t.Helper()
	data := filepath.Join(artifacts, "profile")
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	for _, p := range []model.Provider{
		{ID: "local", Name: "本地模型", Protocol: model.Chat, Models: []model.Model{{ID: "Qwen3.5"}}},
		{ID: "team", Name: "团队服务", Protocol: model.Responses, Models: []model.Model{{ID: "GPT-5.4"}}},
	} {
		p.BaseURL = "http://127.0.0.1:1/v1"
		if err := core.Execute(t.Context(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: p}}); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

func captureFileSubagentModel(app *nativeApp, name string) {
	app.t.Helper()
	if err := app.client.call("idle", map[string]int{"timeout": 2000}, nil); err != nil {
		app.t.Fatal(err)
	}
	app.capture(name)
}
