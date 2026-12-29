//go:build e2e

package e2e

import (
	"fmt"
	"math"
	"os"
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

func TestDesktopLocalTerminalQuote(t *testing.T) {
	requireNativeDesktop(t)
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "data")
	core := openProfile(t, data)
	execute(t, core, contracts.CreateSession{Name: "Quote terminal"})
	session := snapshot(t, core).Sessions[0]
	id := session.ID
	closeProfile(t, core)
	app := startAppReady(t, binary, artifacts, "terminal-quote", data, "input", "--local", "--route", "chat/"+id, "--width", "1520", "--height", "920")
	app.act("titlebar-right-pane", "press", "")
	app.act("terminal", "press", "")
	terminalID := strings.TrimPrefix(app.awaitKeyPrefix("terminal-body:"), "terminal-body:")
	app.captureAfterIdle("terminal-open")
	body := app.waitKey("terminal-body:" + terminalID).Bounds
	event := func(kind string, x, y float64) {
		t.Helper()
		if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": kind, "x": x, "y": y}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	drag := func(x, y, toX, toY float64) {
		t.Helper()
		event("pointerMove", x, y)
		event("pointerDown", x, y)
		event("pointerMove", x+10, y)
		event("pointerMove", toX, toY)
		event("pointerUp", toX, toY)
	}
	event("pointerDown", body.X+30, body.Y+30)
	event("pointerUp", body.X+30, body.Y+30)
	if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": "text", "text": "echo GCodeQuoteCheck"}, {"type": "key", "key": "Enter"},
		{"type": "text", "text": "echo ready > gcode-output-ready.txt"}, {"type": "key", "key": "Enter"}}}, nil); err != nil {
		t.Fatal(err)
	}
	app.await("terminal completed the output command", func() error {
		_, err := os.Stat(filepath.Join(session.CWD, "gcode-output-ready.txt"))
		return err
	})
	app.await("select terminal output", func() error {
		drag(body.X+3, body.Y+3, body.X+body.Width-16, body.Y+body.Height/2)
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		_, err = tree.findKey("terminal-quote:" + terminalID)
		return err
	})
	app.captureAfterIdle("terminal-selected")
	from := app.waitKey("terminal-quote:" + terminalID).Bounds
	target := app.waitKey("pane:chat").Bounds
	drag(from.X+from.Width/2, from.Y+from.Height/2, target.X+target.Width/2, target.Y+target.Height/2)
	app.await("terminal quote in composer", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		input, err := tree.findKey("input")
		if err != nil {
			return err
		}
		if !strings.Contains(input.Value, "GCodeQuoteCheck") {
			return fmt.Errorf("missing output in composer, length %d", len(input.Value))
		}
		return nil
	})
	app.captureAfterIdle("terminal-dropped")
}
