package desktop

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSidebarProjectActionGlyph(t *testing.T) {
	a := thinkingStreamingApp(t)
	id := a.state.Runs[0].SessionID
	msg := &a.state.Messages[id][1]
	for _, name := range []string{"shell", "read", "write", "edit", "grep", "glob", "web_fetch", "web_search", "browser_navigate", "browser_read", "browser_interact", "browser_screenshot", "browser_eval", "task_status", "task_output", "task_stop", "update_plan", "unknown"} {
		b := contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{Name: name, Status: "running"}}
		msg.Blocks = []contracts.Block{b}
		_, _, want := activityTitle(b)
		if got := a.projectActionFor(id).glyph; got != want || assets.Icon(got) == nil && assets.Glyph(got) == nil {
			t.Errorf("%s: got %q want available %q", name, got, want)
		}
		b.Tool.Status = "completed"
		if got := a.projectActionFor(id).glyph; got != "more-horizontal" {
			t.Fatalf("completed %s left %s", name, got)
		}
	}
}

func TestSidebarProjectActionRows(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		a := sidebarLayoutApp(t)
		a.state.Settings.Appearance.Mode = mode
		a.state.Settings.Appearance.ReduceMotion = true
		a.sidebarWidth = 264
		a.state.Runs = nil
		a.sessionSubscriptionGeneration = 1
		a.sessionSubscriptionScope = []string{"other"}
		names := []string{"read", "shell", "grep", "edit", "web_fetch"}
		for i, name := range names {
			session := &a.state.Sessions[i]
			session.Status = contracts.Working
			_, _, session.ActivityGlyph = activityTitle(contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{Name: name}})
			a.state.Runs = append(a.state.Runs, contracts.Run{ID: name, SessionID: session.ID, Status: contracts.RunStatusRunning, StartedAt: time.Now()})
		}
		var c *ui.Context
		tt := ui.NewTester(func() { c = ui.Current(); a.View() }, 1100, 850)
		tt.SetLocale("zh-CN")
		tt.Frame()
		row, ok := tt.Find(a.state.Sessions[0].Title)
		if !ok {
			t.Fatalf("project row missing: %v", tt.Texts())
		}
		if dir := os.Getenv("GCODE_TRANSCRIPT_EVIDENCE"); dir != "" {
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("project-%s.png", mode)))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, tt.Image().SubImage(image.Rect(0, 0, 264, 550)))
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		c.Post(func() {
			a.applyEvent(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: "layout-0", RunID: "read", Revision: a.state.Revision + 1, ActivityGlyph: "terminal"})
		})
		tt.Frame()
		if got := a.projectActionFor("layout-0").glyph; got != "terminal" {
			t.Fatalf("background action %q", got)
		}
		if updated, ok := tt.Find(a.state.Sessions[0].Title); !ok || updated != row {
			t.Fatalf("title moved from %v to %v", row, updated)
		}
		tt.Close()
	}
}
