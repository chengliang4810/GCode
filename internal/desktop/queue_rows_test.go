package desktop

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

func TestQueueRowsStayInsideComposerWidth(t *testing.T) {
	for _, width := range []int{700, 1320, 2048} {
		for _, dark := range []bool{false, true} {
			for _, empty := range []bool{false, true} {
				t.Run(fmt.Sprintf("width=%d/dark=%t/empty=%t", width, dark, empty), func(t *testing.T) {
					a, _ := queueRowApp(t)
					a.state.Settings.Appearance.ThemeID = "gcode-light"
					if dark {
						a.state.Settings.Appearance.ThemeID = "gcode-dark"
					}
					if empty {
						a.state.Messages[a.sessionID] = nil
						a.state.Revision++
					}
					tt := ui.NewTester(a.View, float32(width), 880)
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
		}
	}
}

// queueCommandRecorder keeps the queue commands the app dispatches so a test
// can read the rows they name.
type queueCommandRecorder struct {
	contracts.Service
	commands []contracts.Command
}

func (s *queueCommandRecorder) Execute(ctx context.Context, command contracts.Command) error {
	if command.Kind == "queue.steer" || command.Kind == "queue.move" {
		s.commands = append(s.commands, command.Clone())
	}
	return s.Service.Execute(ctx, command)
}

func queueRowApp(t *testing.T) (*App, *queueCommandRecorder) {
	t.Helper()
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.state.Runtime = &contracts.RuntimeInfo{}
	a.state.Queue = []contracts.QueuedMessage{
		{ID: "queue-1", SessionID: firstID, Text: "First queued message"},
		{ID: "queue-2", SessionID: firstID, Text: "Second queued message"},
	}
	recorder := &queueCommandRecorder{Service: a.service}
	a.service = recorder
	return a, recorder
}

func TestQueueRowSteers(t *testing.T) {
	a, recorder := queueRowApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	if _, ok := tt.Find("Send as steering"); !ok {
		t.Fatal("the queue row has no Send now action")
	}
	if err := tt.Click("Send as steering"); err != nil {
		t.Fatal(err)
	}
	if len(recorder.commands) != 1 || recorder.commands[0].Kind != "queue.steer" || recorder.commands[0].ID != "queue-1" {
		t.Fatalf("queue commands = %+v", recorder.commands)
	}
}

// The queue row drags as a whole: dropping a row over the lower half of
// another moves it after that row, and the command names both rows.
func TestQueueRowDragReorders(t *testing.T) {
	a, recorder := queueRowApp(t)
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
	if len(recorder.commands) != 1 || recorder.commands[0].Kind != "queue.move" {
		t.Fatalf("queue commands = %+v", recorder.commands)
	}
	move := *recorder.commands[0].Reorder
	if move.SourceID != "queue-1" || move.TargetID != "queue-2" || !move.After {
		t.Fatalf("move = %+v", move)
	}
}
