//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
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
	for _, tc := range []struct {
		name, theme, width string
	}{
		{name: "wide-light", theme: "light", width: "1320"},
		{name: "narrow-light", theme: "light", width: "900"},
		{name: "wide-dark", theme: "dark", width: "1320"},
		{name: "narrow-dark", theme: "dark", width: "900"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := virtualRouteFixture(t, artifacts)
			windowWidth, err := strconv.ParseFloat(tc.width, 64)
			if err != nil {
				t.Fatal(err)
			}
			app := startAppReady(t, binary, artifacts, "settings", data, "settings-nav-Virtual routes", "--local", "--route", "settings/Virtual routes", "--language", "zh-CN", "--appearance", tc.theme, "--width", tc.width, "--height", "720")
			for _, id := range []string{"fable", "opus", "sonnet", "haiku"} {
				card := app.waitKey("virtual-route-card:" + id)
				if card.Bounds.Width <= 0 || card.Bounds.Height <= 0 || card.Bounds.X < 0 || card.Bounds.X+card.Bounds.Width > windowWidth+1 {
					t.Fatalf("route card %s is clipped: %+v", id, card.Bounds)
				}
			}
			first := app.waitKey("virtual-route-card:fable")
			last := app.waitKey("virtual-route-card:haiku")
			if tc.width == "900" && last.Bounds.Y <= first.Bounds.Y {
				t.Fatalf("narrow route cards did not wrap: first=%+v last=%+v", first.Bounds, last.Bounds)
			}
			if tc.width == "1320" && last.Bounds.Y != first.Bounds.Y {
				t.Fatalf("wide route cards did not share a row: first=%+v last=%+v", first.Bounds, last.Bounds)
			}
			captureRouteView(app, "routes-initial")

			// Built-in identity is fixed, but its optional alias is editable.
			app.act("edit-route-fable", "press", "")
			app.waitKey("route-alias")
			app.act("route-alias", "setValue", "困难")
			app.act("route-save", "press", "")
			app.await("built-in alias persisted", func() error {
				_, snapshot, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				for _, route := range snapshot.VirtualRoutes {
					if route.ID == "fable" {
						if route.Name != "fable" || route.Alias != "困难" {
							return fmt.Errorf("unexpected built-in alias: %+v", route)
						}
						return nil
					}
				}
				return fmt.Errorf("fable route missing")
			})
			captureRouteView(app, "builtin-alias")

			// Custom routes are ordered failover lists and never expose an alias.
			app.act("add-virtual-route", "press", "")
			app.act("route-name", "setValue", "日常开发")
			app.act("route-add-models", "press", "")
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
			dragMember := func(source, target string, after bool) {
				t.Helper()
				from := app.waitKey("route-member-name-" + source)
				to := app.waitKey("route-member-name-" + target)
				x := from.Bounds.X + from.Bounds.Width/2
				y := from.Bounds.Y + from.Bounds.Height/2
				targetY := to.Bounds.Y + 3
				if after {
					targetY = to.Bounds.Y + to.Bounds.Height - 3
				}
				for _, event := range []map[string]any{
					{"type": "pointerMove", "x": x, "y": y},
					{"type": "pointerDown", "x": x, "y": y},
					{"type": "pointerMove", "x": x + 12, "y": y},
					{"type": "pointerMove", "x": x, "y": targetY},
					{"type": "pointerUp", "x": x, "y": targetY},
				} {
					if err := app.client.call("input", map[string]any{"events": []map[string]any{event}}, nil); err != nil {
						t.Fatal(err)
					}
				}
			}
			dragMember("local/Qwen3.5", "team/GPT-5.4", true)
			app.await("pointer reorder moved the fallback first", func() error {
				tree, err := app.client.tree()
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
				if team.Bounds.Y >= local.Bounds.Y {
					return fmt.Errorf("fallback did not move above primary: team=%+v local=%+v", team.Bounds, local.Bounds)
				}
				return nil
			})
			captureRouteView(app, "custom-editor-pointer")
			app.act("route-member-up-local/Qwen3.5", "press", "")
			captureRouteView(app, "custom-editor")
			app.waitKey("route-save")
			app.act("route-save", "press", "")
			var route contracts.VirtualRoute
			app.await("ordered route persisted by the host", func() error {
				_, s, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				index := slices.IndexFunc(s.VirtualRoutes, func(candidate contracts.VirtualRoute) bool { return candidate.Name == "日常开发" })
				if index < 0 || len(s.VirtualRoutes[index].Members) != 2 {
					return fmt.Errorf("route not persisted: %+v", s.VirtualRoutes)
				}
				route = s.VirtualRoutes[index]
				if route.Name != "日常开发" || route.Members[0].ModelID != "local/Qwen3.5" || route.Members[1].ModelID != "team/GPT-5.4" {
					return fmt.Errorf("wrong saved route: %+v", route)
				}
				if route.Alias != "" {
					return fmt.Errorf("custom route unexpectedly has alias: %q", route.Alias)
				}
				return nil
			})
			captureRouteView(app, "routes-custom")

			// Names and aliases share one namespace. The failed save must leave the
			// draft open so the user can correct it without losing members.
			app.act("add-virtual-route", "press", "")
			app.act("route-name", "setValue", "困难")
			app.act("route-save", "press", "")
			app.await("duplicate route name error is visible", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("virtual-route-dialog-error")
				if err != nil {
					return err
				}
				if !strings.Contains(node.Label, "名称或别名已被使用") {
					return fmt.Errorf("unexpected duplicate error: %q", node.Label)
				}
				return nil
			})
			captureRouteView(app, "duplicate-name-error")
			app.act("route-cancel", "press", "")

			app.waitKey("edit-route-" + route.ID)

			// Main composer projection exposes the saved, non-empty route.
			app.act("back-to-conversations", "press", "")
			app.act("model-trigger", "press", "")
			app.act("model-provider:"+contracts.VirtualRouteProviderID, "press", "")
			app.waitKey("model-choice:" + route.ModelKey())
			captureRouteView(app, "main-route-picker")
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
			captureRouteView(app, "main-route-selected")
			app.act("model-trigger", "press", "")
			app.act("model-route-settings", "press", "")
			app.act("delete-route-"+route.ID, "press", "")
			app.waitKey("settings-remove-confirm-action")
			captureRouteView(app, "delete-route-confirmation")
			app.act("settings-remove-cancel", "press", "")
			app.act("delete-route-"+route.ID, "press", "")
			app.act("settings-remove-confirm-action", "press", "")
			app.await("custom route deletion persisted", func() error {
				_, state, _, err := readFixtureIndex(data)
				if err != nil {
					return err
				}
				if slices.ContainsFunc(state.VirtualRoutes, func(candidate contracts.VirtualRoute) bool { return candidate.ID == route.ID }) {
					return fmt.Errorf("deleted route %q was retained", route.Name)
				}
				return nil
			})
			app.stop()
		})
	}
}
