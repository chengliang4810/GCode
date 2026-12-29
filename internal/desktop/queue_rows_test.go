package desktop

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

func TestQueueRowsStayInsideComposerWidth(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, empty := range []bool{false, true} {
			t.Run(fmt.Sprintf("dark=%t/empty=%t", dark, empty), func(t *testing.T) {
				a := queueRowApp(t)
				a.state.Settings.Appearance.ThemeID = "gcode-light"
				if dark {
					a.state.Settings.Appearance.ThemeID = "gcode-dark"
				}
				if empty {
					a.state.Messages[a.sessionID] = nil
					a.state.Revision++
				}
				tt := ui.NewTester(a.View, 700, 880)
				defer tt.Close()
				for _, width := range []int{700, 1320, 2048} {
					t.Run(fmt.Sprintf("width=%d", width), func(t *testing.T) {
						tt.Resize(float32(width), 880)
						tt.Advance(time.Second)
						tt.Frame()
						surface := a.composerSurface
						if surface.W <= 0 || surface.H <= 0 {
							t.Fatalf("composer has no geometry: %+v", surface)
						}
						for _, label := range []string{"First queued message", "Second queued message", "Send as steering", "Edit queued message", "Remove queued message"} {
							bounds, ok := tt.Find(label)
							if !ok {
								t.Fatalf("queue control missing: %s", label)
							}
							if bounds.X < surface.X || bounds.X+bounds.W > surface.X+surface.W || bounds.Y+bounds.H > surface.Y {
								t.Fatalf("%s=%+v must stay above and within composer=%+v", label, bounds, surface)
							}
						}
						writeModelSurfaceEvidence(t, fmt.Sprintf("queue-width-%d-dark-%t-empty-%t", width, dark, empty), tt, map[string]any{"composer": surface})
					})
				}
			})
		}
	}
}

func queueRowApp(t *testing.T) *App {
	t.Helper()
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.state.Runtime = &contracts.RuntimeInfo{}
	a.state.Runs = append(a.state.Runs, contracts.Run{ID: "running", SessionID: firstID, Status: contracts.RunStatusRunning, StartedAt: time.Now()})
	a.state.Queue = []contracts.QueuedMessage{
		{ID: "queue-1", SessionID: firstID, Text: "First queued message"},
		{ID: "queue-2", SessionID: firstID, Text: "Second queued message"},
	}
	holdDesktopJobs(t, a)
	return a
}

func TestQueueRowSteers(t *testing.T) {
	a := queueRowApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	if _, ok := tt.Find("Send as steering"); !ok {
		t.Fatal("the queue row has no steering action")
	}
	if err := tt.Click("Send as steering"); err != nil {
		t.Fatal(err)
	}
	if len(queuedOperations[contracts.SteerQueuedMessage](a)) != 1 || queuedOperations[contracts.SteerQueuedMessage](a)[0].ID != "queue-1" || queuedOperations[contracts.SteerQueuedMessage](a)[0].RunID != "running" {
		t.Fatalf("queue commands = %+v", queuedOperations[contracts.SteerQueuedMessage](a))
	}
}

// The queue row drags as a whole: dropping a row over the lower half of
// another moves it after that row, and the command names both rows.
func TestQueueRowDragReorders(t *testing.T) {
	a := queueRowApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	source, ok := tt.Find("First queued message")
	if !ok {
		t.Fatal("the first queue row is not laid out")
	}
	target, ok := tt.Find("Second queued message")
	if !ok {
		t.Fatal("the second queue row is not laid out")
	}
	tt.Press(ui.Point{X: source.X + source.W/2, Y: source.Y + source.H/2}, 0)
	tt.MoveTo(ui.Point{X: target.X + target.W/2, Y: target.Y + target.H*.8})
	tt.Frame()
	tt.Release(ui.Point{X: target.X + target.W/2, Y: target.Y + target.H*.8})
	tt.Frame()
	if len(queuedOperations[contracts.MoveQueuedMessage](a)) != 1 {
		t.Fatalf("queue commands = %+v", queuedOperations[contracts.MoveQueuedMessage](a))
	}
	move := *queuedOperations[contracts.MoveQueuedMessage](a)[0].Reorder
	if move.SourceID != "queue-1" || move.TargetID != "queue-2" || !move.After {
		t.Fatalf("move = %+v", move)
	}
}

func TestPausedQueueActionsTargetTheDisplayedPauseAndRow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{700, 1320} {
			t.Run(fmt.Sprintf("dark=%t/width=%d", dark, width), func(t *testing.T) {
				a := queueRowApp(t)
				a.state.Settings.Appearance.ThemeID = "gcode-light"
				if dark {
					a.state.Settings.Appearance.ThemeID = "gcode-dark"
				}
				a.state.Runs[len(a.state.Runs)-1].Status = contracts.RunStatusInterrupted
				a.state.Sessions[a.state.SessionIndex(a.sessionID)].QueuePauseID = "pause"
				tt := ui.NewTester(a.View, float32(width), 880)
				defer tt.Close()
				tt.Advance(time.Second)
				tt.Frame()
				if a.palette.Dark != dark {
					t.Fatal("unexpected theme")
				}
				if _, ok := tt.Find("Send as steering"); ok {
					t.Fatal("idle queue still offers steering")
				}
				boxes := map[string]any{"composer": a.composerSurface}
				for _, label := range []string{"Run this message", "Resume queue", "Edit queued message", "Remove queued message"} {
					box, ok := tt.Find(label)
					if !ok || box.W <= 0 || box.H <= 0 || box.X < a.composerSurface.X || box.X+box.W > a.composerSurface.X+a.composerSurface.W || box.Y+box.H > a.composerSurface.Y {
						t.Fatalf("queue control %q outside composer: %+v", label, box)
					}
					boxes[label] = box
				}
				writeModelSurfaceEvidence(t, fmt.Sprintf("queue-paused-%d-dark-%t", width, dark), tt, boxes)
				if err := tt.Click("Run this message"); err != nil {
					t.Fatal(err)
				}
				rows := queuedOperations[contracts.RunQueuedMessage](a)
				if len(rows) != 1 || rows[0].SessionID != a.sessionID || rows[0].ID != "queue-1" || len(queuedOperations[contracts.ResumeQueue](a)) != 0 {
					t.Fatal("single row action released the queue")
				}
				if err := tt.Click("Resume queue"); err != nil {
					t.Fatal(err)
				}
				ops := queuedOperations[contracts.ResumeQueue](a)
				if len(ops) != 1 || ops[0].SessionID != a.sessionID || ops[0].PauseID != "pause" {
					t.Fatal("resume did not identify this pause")
				}
			})
		}
	}
}
