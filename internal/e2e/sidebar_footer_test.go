//go:build e2e

package e2e

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/appinfo"
	"gcode/internal/design"
)

func TestDesktopLocalSidebarFooter(t *testing.T) {
	for _, test := range []struct {
		name, language, appearance, width string
	}{
		{"english-light", "en", "light", "1320"},
		{"chinese-dark-narrow", "zh-CN", "dark", "900"},
	} {
		t.Run(test.name, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			app := startApp(t, binary, artifacts, "local", filepath.Join(artifacts, "data"),
				"--local", "--language", test.language, "--appearance", test.appearance, "--width", test.width)
			app.waitKey("sidebar-settings")
			assertFooterActions(t, app)
			app.act("back-to-conversations", "press", "")
			app.await("returned to conversations", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("settings-nav-General"); err == nil {
					return fmt.Errorf("settings has not closed")
				}
				return nil
			})
			app.capture("footer")
			button := app.waitKey("sidebar-settings").Bounds
			for _, kind := range []string{"pointerMove", "pointerDown", "pointerUp"} {
				if err := app.client.call("input", map[string]any{"events": []map[string]any{{
					"type": kind, "x": button.X + button.Width/2, "y": button.Y + button.Height/2,
				}}}, nil); err != nil {
					t.Fatal(err)
				}
			}
			app.waitKey("Compact mode")
			app.capture("settings-entry")
			app.act("back-to-conversations", "press", "")
			divider := app.waitKey("seam:chat")
			seam := divider.Bounds.X + divider.Bounds.Width/2
			middle := divider.Bounds.Y + divider.Bounds.Height/2
			target := float64(design.SidebarMax) - 1
			for _, event := range []map[string]any{
				{"type": "pointerMove", "x": seam, "y": middle},
				{"type": "pointerDown", "x": seam, "y": middle},
				{"type": "pointerMove", "x": target, "y": middle},
			} {
				if err := app.client.call("input", map[string]any{"events": []map[string]any{event}}, nil); err != nil {
					t.Fatal(err)
				}
			}
			app.await("widened sidebar retains fixed footer gaps and left alignment", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				footer, err := tree.findKey("sidebar-footer")
				if err != nil {
					return err
				}
				if math.Abs(footer.Bounds.Width-target) > 1 {
					return fmt.Errorf("sidebar footer width=%v, want %v", footer.Bounds.Width, target)
				}
				return nil
			})
			if err := app.client.call("input", map[string]any{"events": []map[string]any{{
				"type": "pointerUp", "x": target, "y": middle,
			}}}, nil); err != nil {
				t.Fatal(err)
			}
			assertFooterActions(t, app)
			if err := app.client.call("idle", map[string]int{"timeout": 2000}, nil); err != nil {
				t.Fatal(err)
			}
			app.capture("wide-sidebar-footer")
			app.act("sidebar-devices", "press", "")
			app.waitKey("pairing-configure-sharing")
			app.waitKey("pairing-switch")
			pairingTree, err := app.client.tree()
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"pairing-qr", "refresh-pairing-invite", "copy-pairing-link"} {
				if _, err := pairingTree.findKey(key); err == nil {
					t.Fatalf("inactive remote access exposed %s", key)
				}
			}
			app.captureAfterIdle("device-pairing")
			app.act("dialog-close", "press", "")
			app.await("device pairing closed", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("pairing-configure-sharing"); err == nil {
					return fmt.Errorf("device pairing remains open")
				}
				return nil
			})
			app.act("sidebar-updates", "press", "")
			app.dismissDevelopmentUpdate(test.language, "footer-update-check")
			app.act("sidebar-settings", "press", "")
			app.act("settings-nav-Devices", "press", "")
			app.waitKey("connection-pair")
			app.capture("devices-layout")
			app.act("settings-nav-General", "press", "")
			app.waitKey("Compact mode")
			app.act("sidebar-usage", "press", "")
			if node := app.waitKey("usage-total"); node.Label != "0" {
				t.Fatalf("empty profile usage total=%q, want 0", node.Label)
			}
			app.capture("usage")
			app.waitKey("usage-range-7")
			app.act("usage-range-30", "press", "")
			app.act("usage-heatmap-weekly", "press", "")
			app.act("usage-heatmap-cumulative", "press", "")
			app.act("usage-heatmap-daily", "press", "")
			app.act("back-to-conversations", "press", "")
			app.await("usage settings closed", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("usage-total"); err == nil {
					return fmt.Errorf("usage settings remain open")
				}
				return nil
			})
			app.act("sidebar-settings", "press", "")
			app.act("settings-nav-General", "press", "")
			app.waitKey("Compact mode")
			tree, err := app.client.tree()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tree.findKey("check-for-updates"); err == nil {
				t.Fatal("software updates remain in General")
			}
			app.act("settings-nav-About", "press", "")
			app.waitKey("about-github")
			app.await("About shows the installed version", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if !activityTreeContains(tree, appinfo.Version) {
					return fmt.Errorf("About does not show version %s", appinfo.Version)
				}
				return nil
			})
			app.capture("about")
			app.act("check-for-updates", "press", "")
			app.dismissDevelopmentUpdate(test.language, "native-updater")
			app.waitKey("sidebar-settings")
			assertFooterActions(t, app)
			app.capture("returned-settings")
		})
	}
}

// The updater owns a separate MyGo window with no application keys. Require
// the development-build message before acting on its unique confirmation.
func (app *nativeApp) dismissDevelopmentUpdate(language, capture string) {
	app.t.Helper()
	title, body, confirm := "Updates Unavailable", "Development builds do not update themselves.", "OK"
	if language == "zh-CN" {
		title, body, confirm = "无法更新", "开发版本不会自行更新。", "好"
	}
	app.await("development build update dialog", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		if !activityTreeContains(tree, title) || !activityTreeContains(tree, body) {
			return fmt.Errorf("development update notice missing")
		}
		id := ""
		for _, node := range tree.Nodes {
			if node.Role == "button" && node.Label == confirm && slices.Contains(node.Actions, "press") {
				if id != "" {
					return fmt.Errorf("duplicate update confirmation")
				}
				id = node.ID
			}
		}
		if id == "" {
			return fmt.Errorf("update confirmation unavailable")
		}
		return nil
	})
	app.capture(capture)
	app.pressLabel(confirm)
}

func assertFooterActions(t *testing.T, app *nativeApp) {
	t.Helper()
	tree, err := app.client.tree()
	if err != nil {
		t.Fatal(err)
	}
	footer, err := tree.findKey("sidebar-footer")
	if err != nil {
		t.Fatal(err)
	}
	var previous accessNode
	for i, key := range []string{"sidebar-settings", "sidebar-usage", "sidebar-devices", "sidebar-updates"} {
		node, err := tree.findKey(key)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if margin := node.Bounds.X - footer.Bounds.X; math.Abs(margin-12) > 1 {
				t.Fatalf("footer icons are not left aligned: left margin=%v", margin)
			}
		} else {
			currentGap := node.Bounds.X - previous.Bounds.X - previous.Bounds.Width
			if math.Abs(node.Bounds.Y-previous.Bounds.Y) > 1 || math.Abs(currentGap-float64(design.Sidebar().FooterGap)) > 1 {
				t.Fatalf("footer spacing/order differs: previous=%+v current=%+v gap=%v", previous.Bounds, node.Bounds, currentGap)
			}
		}
		previous = node
	}
}
