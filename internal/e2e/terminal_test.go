//go:build e2e

package e2e

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestDesktopLocalTerminalSessionSwitch(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			core := openProfile(t, data)
			execute(t, core, contracts.CreateSession{Name: "First terminal"})
			execute(t, core, contracts.CreateSession{Name: "Second terminal"})
			sessions := snapshot(t, core).Sessions
			if len(sessions) != 2 || sessions[0].CWD == sessions[1].CWD {
				t.Fatal("expected separate session directories")
			}
			closeProfile(t, core)
			app := startApp(t, binary, artifacts, "terminals", data, "--local", "--appearance", appearance, "--width", "1480", "--height", "880")
			app.act("back-to-conversations", "press", "")
			openSession := func(id string) {
				t.Helper()
				app.act("sidebar-session:"+id, "press", "")
				app.waitKey("transcript-scope:" + id)
			}
			ids := make(map[string]string)
			check := func() {
				t.Helper()
				app.await("terminal ownership in session journals", func() error {
					state, err := readCommittedSnapshot(data)
					if err != nil {
						return err
					}
					if len(state.Terminals) != len(ids) {
						return fmt.Errorf("persisted terminals %d, want %d", len(state.Terminals), len(ids))
					}
					for _, terminal := range state.Terminals {
						if ids[terminal.SessionID] != terminal.ID || terminal.Status != "running" {
							return fmt.Errorf("terminal %q has unexpected owner %q or status %q", terminal.ID, terminal.SessionID, terminal.Status)
						}
					}
					return nil
				})
			}
			for _, session := range sessions {
				openSession(session.ID)
				// A closing pane can remain checked after the transcript has switched.
				app.waitChecked("titlebar-right-pane", false)
				app.act("titlebar-right-pane", "press", "")
				app.waitChecked("titlebar-right-pane", true)
				app.act("terminal", "press", "")
				id := strings.TrimPrefix(app.awaitKeyPrefix("terminal-body:"), "terminal-body:")
				app.waitKey("terminal:" + id)
				ids[session.ID] = id
				check()
			}
			if err := app.client.call("idle", map[string]int{"timeout": 2000}, nil); err != nil {
				t.Fatal(err)
			}
			key := "terminal-body:" + ids[sessions[1].ID]
			before := app.waitKey(key).Bounds
			grip := app.waitKey("seam:right").Bounds
			x, y := grip.X+grip.Width/2, grip.Y+grip.Height/2
			pointer := func(kind string, at float64) {
				t.Helper()
				if err := app.client.call("input", map[string]any{"events": []map[string]any{{
					"type": kind, "x": at, "y": y,
				}}}, nil); err != nil {
					t.Fatal(err)
				}
			}
			pointer("pointerMove", x)
			pointer("pointerDown", x)
			for _, dx := range []float64{80, 32} {
				pointer("pointerMove", x-dx)
				app.await("running terminal follows the held divider", func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					body, err := tree.findKey(key)
					if err != nil {
						return err
					}
					if math.Abs(body.Bounds.Width-before.Width-dx) > 1 || math.Abs(body.Bounds.X-before.X+dx) > 1 {
						return fmt.Errorf("drag %g: terminal bounds %+v -> %+v", dx, before, body.Bounds)
					}
					return nil
				})
			}
			pointer("pointerUp", x-32)
			for _, session := range sessions {
				openSession(session.ID)
				app.waitChecked("titlebar-right-pane", true)
				id := ids[session.ID]
				app.waitKey("terminal-body:" + id)
				app.act("workspace-close:terminal:"+id, "press", "")
				delete(ids, session.ID)
				check()
			}
		})
	}
}
