package desktop

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The return button floats at the transcript's tail, a shared gap above
// the visible area. A todo panel growing over the composer may shrink that
// area, but the button must stay at its bottom, not drift into its content.
func TestBackToLatestStaysPutWhenTodosToggle(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.Appearance.ReduceMotion = true
	a.state.Messages[a.sessionID] = transcriptTurns(a.sessionID, 3)
	messages := a.state.Messages[a.sessionID]
	last := &messages[len(messages)-1]
	last.Blocks = append(last.Blocks, contracts.Block{ID: "todo", Kind: "todos", Todos: testTodos(10, 4)})
	a.state.Revision++
	a.publishTranscriptUpdates()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	if err := tt.Click("Go to message 1: Prompt 00"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	const label = "Back to latest"
	assertTail := func() {
		t.Helper()
		button, ok := tt.Find(label)
		if !ok {
			t.Fatal("return button missing while reading history")
		}
		viewport := a.activePaneScroll().viewport().bounds
		if gap := viewport.Y + viewport.H - (button.Y + button.H); gap != design.SpaceMD {
			t.Fatalf("return button left the tail: gap %g, button %+v, viewport %+v", gap, button, viewport)
		}
		composer, ok := tt.Find("Message")
		if !ok {
			t.Fatal("composer missing")
		}
		if button.Y+button.H > composer.Y {
			t.Fatalf("return button overlaps the composer: button %+v, composer %+v", button, composer)
		}
	}
	assertTail()
	for _, toggle := range []string{"Expand todos", "Collapse todos"} {
		if err := tt.Click(toggle); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		assertTail()
	}
}

func TestSessionStorageErrorKeepsTranscriptBounds(t *testing.T) {
	a, tt := messageRailTester(t, 360, false, 3)
	a.activePaneScroll().jump(0, s.Start, false)
	tt.Frame()
	const label = "Prompt 00"
	before, ok := tt.Find(label)
	if !ok {
		t.Fatal("first prompt missing")
	}
	for _, detail := range []string{"storage offline", strings.Repeat("long storage error ", 30), ""} {
		for i := range a.state.Sessions {
			if a.state.Sessions[i].ID == a.sessionID {
				a.state.Sessions[i].StorageError = detail
			}
		}
		tt.Frame()
		if after, ok := tt.Find(label); !ok || after != before {
			t.Errorf("storage detail of length %d moved the prompt: %+v -> %+v", len(detail), before, after)
		}
	}
}
