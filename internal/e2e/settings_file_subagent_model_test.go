//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestDesktopLocalFileSubagentModelOverride(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := virtualRouteFixture(t, artifacts)
			file := filepath.Join(data, "agents", "reviewer.md")
			source := "---\nname: reviewer\ndescription: Review the requested changes.\nmodel: mini\n---\nReview the fixture.\n"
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
			awaitText("继承对话模型")
			awaitText("本机找不到虚拟路由 mini")
			captureRouteView(app, "file-model-route-missing")
			app.act("settings-nav-Virtual routes", "press", "")
			app.act("add-virtual-route", "press", "")
			app.act("route-name", "setValue", "mini")
			app.act("route-save", "press", "")
			app.awaitKeyPrefix("virtual-route-card:route-")
			app.act("settings-nav-Subagents", "press", "")
			app.act("file-subagent-edit:reviewer", "press", "")
			app.waitKey("file-subagent-save")
			app.await("the file route resolves to mini", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				model, err := tree.findKey("file-subagent-editor-effective-model")
				if err != nil || !strings.Contains(model.Label+model.Value, "mini") {
					return fmt.Errorf("resolved file label: %+v %v", model, err)
				}
				return nil
			})
			captureRouteView(app, "file-model-route-restored")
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
			captureRouteView(app, "file-model-settings-inherit")
			app.act("file-subagent-edit:reviewer", "press", "")
			app.act("settings-model-trigger", "press", "")
			app.act("model-provider:"+contracts.VirtualRouteProviderID, "press", "")
			app.waitKey("model-choice:virtual:opus")
			tree, err := app.client.tree()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tree.findKey("model-provider:local"); err == nil {
				t.Fatal("file agent selector offered a concrete provider")
			}
			captureRouteView(app, "file-model-route-options")
			app.act("model-choice:virtual:opus", "press", "")
			app.act("file-subagent-save", "press", "")
			app.await("the empty built-in route is saved for the file agent", func() error {
				_, state, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				for _, profile := range state.Settings.Subagents {
					if profile.ID == "reviewer" && profile.Model != nil && profile.Model.ModelID == "virtual:opus" {
						return nil
					}
				}
				return fmt.Errorf("missing opus route override")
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
				if err != nil || label.Label != "mini" {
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
