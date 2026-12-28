//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"gcode/internal/browser/pinchinstall"
	"gcode/internal/contracts"
)

func TestDesktopBrowserEngines(t *testing.T) {
	binary, artifacts := testPaths(t)
	data := browserTestDirectory(t)
	core := openProfile(t, data)
	execute(t, core, contracts.CreateSession{Name: "整理项目文档"})
	execute(t, core, contracts.CreateSession{Name: "检查网页预览"})
	sessions := snapshot(t, core).Sessions
	if len(sessions) != 2 {
		t.Fatalf("created %d conversations", len(sessions))
	}
	first, other := sessions[0].ID, sessions[1].ID
	closeProfile(t, core)
	path := os.Getenv("GCODE_TEST_PINCHTAB")
	if path != "" {
		t.Setenv("GCODE_PINCHTAB", path)
		t.Setenv("GCODE_CHROME", os.Getenv("GCODE_TEST_CHROME"))
	}
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			width := "1240"
			if mode == "dark" {
				width = "900"
			}
			app := startApp(t, binary, artifacts, "browser-engines-"+mode, data, "--local", "--language", "zh-CN", "--appearance", mode, "--width", width, "--height", "800")
			defer app.stop()
			app.act("settings-agent-browser", "press", "")
			app.waitKey("agent-browser-export")
			app.waitKey("agent-browser-version")
			app.act("dialog-close", "press", "")
			app.act("back-to-conversations", "press", "")
			open := func(id, choice string) {
				t.Helper()
				app.act("sidebar-session:"+id, "press", "")
				app.act("sidebar-settings", "press", "")
				app.act("settings-nav-General", "press", "")
				app.act("settings-agent-browser", "press", "")
				app.waitChecked("agent-browser-"+choice, true)
				app.waitKey("agent-browser-invite")
				app.waitKey("agent-browser-export")
			}
			open(first, "automatic")
			app.act("agent-browser-chrome", "press", "")
			app.await("Chrome instructions before consent", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				status, err := tree.findKey("agent-browser-chrome-status")
				if err != nil {
					return err
				}
				if !strings.Contains(status.Label, "下方按钮") {
					return fmt.Errorf("expected instructions for explicit authorization")
				}
				if _, err := tree.findKey("agent-browser-revoke"); err == nil {
					return fmt.Errorf("Chrome was activated before consent")
				}
				return nil
			})
			app.waitChecked("agent-browser-automatic", true)
			app.act("agent-browser-embedded", "press", "")
			app.waitChecked("agent-browser-embedded", true)
			choice := "embedded"
			if path != "" {
				if version := app.waitKey("agent-browser-version"); !strings.Contains(version.Label, pinchinstall.Version) {
					t.Fatal("the installed browser was not detected")
				}
				app.act("agent-browser-pinchtab", "press", "")
				app.waitChecked("agent-browser-pinchtab", true)
				choice = "pinchtab"
			}
			app.captureAfterIdle("engines-" + mode)
			app.act("dialog-close", "press", "")
			app.act("back-to-conversations", "press", "")
			open(other, "automatic")
			app.act("dialog-close", "press", "")
			app.act("back-to-conversations", "press", "")
			open(first, choice)
			app.act("dialog-close", "press", "")
		})
	}
}
