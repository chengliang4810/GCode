//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func virtualRouteFixture(t *testing.T, artifacts string) string {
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

func captureRouteView(app *nativeApp, name string) {
	app.t.Helper()
	if err := app.client.call("idle", map[string]int{"timeout": 2000}, nil); err != nil {
		app.t.Fatal(err)
	}
	app.capture(name)
}

func TestDesktopLocalVirtualRoutes(t *testing.T) {
	for _, tc := range []struct{ theme, width string }{{"light", "1100"}, {"dark", "900"}} {
		t.Run(tc.theme, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := virtualRouteFixture(t, artifacts)
			app := startAppReady(t, binary, artifacts, "settings", data, "add-provider", "--local", "--route", "settings/Model settings", "--language", "zh-CN", "--appearance", tc.theme, "--width", tc.width, "--height", "720")
			app.waitKey("settings-nav-Virtual routes")
			captureRouteView(app, "settings-menu")
			app.act("settings-nav-Virtual routes", "press", "")
			app.act("add-virtual-route", "press", "")
			app.act("route-name", "setValue", "日常开发")
			app.act("route-add-models", "press", "")
			captureRouteView(app, "add-members")
			for _, m := range []struct{ provider, model string }{{"local", "Qwen3.5"}, {"team", "GPT-5.4"}} {
				app.act("route-add-member:"+m.provider+"/"+m.model, "press", "")
				app.await("member appeared in editor", func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					for _, n := range tree.Nodes {
						if n.Role == "button" && strings.Contains(n.Label, m.model) && strings.Contains(n.Label, "移除") {
							return nil
						}
					}
					return fmt.Errorf("member %s missing", m.model)
				})
			}
			app.waitKey("route-save")
			captureRouteView(app, "edit-route")
			app.act("route-save", "press", "")
			var route contracts.VirtualRoute
			app.await("two members persisted by the host", func() error {
				_, s, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				if len(s.VirtualRoutes) != 1 || len(s.VirtualRoutes[0].Members) != 2 {
					return fmt.Errorf("route not persisted")
				}
				route = s.VirtualRoutes[0]
				if route.Name != "日常开发" || route.Members[0].ModelID != "local/Qwen3.5" || route.Members[1].ModelID != "team/GPT-5.4" {
					return fmt.Errorf("wrong saved route: %+v", route)
				}
				return nil
			})
			app.waitKey("edit-route-" + route.ID)
			captureRouteView(app, "routes")
			app.act("settings-nav-Subagents", "press", "")
			app.act("add-subagent", "press", "")
			app.act("subagent-name", "setValue", "代码审阅员")
			app.act("subagent-description", "setValue", "审阅代码改动")
			app.act("subagent-prompt", "setValue", "请检查代码。")
			app.act("settings-model-trigger", "press", "")
			app.act("model-provider:"+contracts.VirtualRouteProviderID, "press", "")
			app.waitKey("model-choice:" + route.ModelKey())
			captureRouteView(app, "subagent-picker")
			app.act("model-choice:"+route.ModelKey(), "press", "")
			app.act("save-subagent", "press", "")
			app.await("subagent route persisted", func() error {
				_, s, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				for _, p := range s.Settings.Subagents {
					if p.Name == "代码审阅员" && p.Model != nil && p.Model.ModelID == route.ModelKey() {
						return nil
					}
				}
				return fmt.Errorf("subagent route missing")
			})
			app.act("back-to-conversations", "press", "")
			app.act("model-trigger", "press", "")
			app.act("model-provider:"+contracts.VirtualRouteProviderID, "press", "")
			app.waitKey("model-choice:" + route.ModelKey())
			captureRouteView(app, "picker")
			app.act("model-choice:"+route.ModelKey(), "press", "")
			app.await("composer selection persisted", func() error {
				_, state, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				if state.Settings.ModelPicker.Selections[contracts.VirtualRouteProviderID].ModelID != route.ModelKey() {
					return fmt.Errorf("route selection not saved")
				}
				return nil
			})
			app.act("model-trigger", "press", "")
			app.act("model-route-settings", "press", "")
			app.waitKey("edit-route-" + route.ID)
			app.stop()
			reopened := startAppReady(t, binary, artifacts, "reopened", data, "edit-route-"+route.ID, "--local", "--route", "settings/Virtual routes", "--language", "zh-CN", "--appearance", tc.theme, "--width", tc.width, "--height", "720")
			reopened.act("edit-route-"+route.ID, "press", "")
			reopened.act("route-name", "setValue", "审阅")
			reopened.act("route-strategy", "press", "")
			reopened.await("six routing strategies available", func() error {
				tree, err := reopened.client.tree()
				if err != nil {
					return err
				}
				for _, name := range []string{"按顺序", "轮询", "加权轮询", "手动指定", "按上下文大小", "响应速度优先"} {
					if !slices.ContainsFunc(tree.Nodes, func(n accessNode) bool { return n.Label == name && slices.Contains(n.Actions, "press") }) {
						return fmt.Errorf("strategy %s missing", name)
					}
				}
				return nil
			})
			captureRouteView(reopened, "strategies")
			pluginActLabel(reopened, "加权轮询")
			pluginActLabel(reopened, "提高权重 本地模型 / Qwen3.5")
			pluginActLabel(reopened, "上移 团队服务 / GPT-5.4")
			reopened.await("updated weights and member order visible", func() error {
				tree, err := reopened.client.tree()
				if err != nil {
					return err
				}
				local, err := tree.findKey("route-member-name-local/Qwen3.5")
				if err != nil {
					return err
				}
				team, err := tree.findKey("route-member-name-team/GPT-5.4")
				if err != nil {
					return err
				}
				weight, err := tree.findKey("route-member-weight-local/Qwen3.5")
				if err != nil {
					return err
				}
				if weight.Label != "权重 2" || team.Bounds.Y >= local.Bounds.Y {
					return fmt.Errorf("waiting for the edited member order and weight")
				}
				return nil
			})
			captureRouteView(reopened, "weights")
			reopened.act("route-save", "press", "")
			reopened.await("edited weights and order persisted", func() error {
				_, s, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				if len(s.VirtualRoutes) == 1 {
					r := s.VirtualRoutes[0]
					if r.Name == "审阅" && r.ID == route.ID && r.Strategy == contracts.RouteWeight && r.Members[1].ModelID == "local/Qwen3.5" && r.Members[1].Weight == 2 {
						return nil
					}
				}
				return fmt.Errorf("edit has not persisted")
			})
			reopened.act("edit-route-"+route.ID, "press", "")
			reopened.act("route-strategy", "press", "")
			pluginActLabel(reopened, "手动指定")
			reopened.act("route-active-model", "press", "")
			pluginActLabel(reopened, "团队服务 / GPT-5.4")
			reopened.act("route-save", "press", "")
			reopened.await("manual member saved", func() error {
				_, s, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				if len(s.VirtualRoutes) != 1 || s.VirtualRoutes[0].Strategy != contracts.RouteManual || s.VirtualRoutes[0].ManualModelID != "team/GPT-5.4" {
					return fmt.Errorf("manual selection not saved")
				}
				return nil
			})
			reopened.act("delete-route-"+route.ID, "press", "")
			reopened.act("settings-remove-confirm-action", "press", "")
			reopened.await("route removed from storage", func() error {
				_, s, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				if len(s.VirtualRoutes) != 0 {
					return fmt.Errorf("route still present")
				}
				return nil
			})
		})
	}
}
