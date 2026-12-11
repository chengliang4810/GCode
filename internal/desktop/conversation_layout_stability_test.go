package desktop

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
)

func TestBackToLatestStaysPutWhenTodosToggle(t *testing.T) {
	a, tt := messageRailTester(t, 900, false, 3)
	messages := a.state.Messages[a.sessionID]
	last := &messages[len(messages)-1]
	last.Blocks = append(last.Blocks, contracts.Block{ID: "todo", Kind: "todos", Todos: testTodos(10, 4)})
	a.state.Revision++
	a.publishTranscriptUpdates()
	tt.Frame()
	if err := tt.Click("Go to message 1: Prompt 00"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	const label = "Back to latest"
	before, ok := tt.Find(label)
	if !ok {
		t.Fatal("return button missing while reading history")
	}
	for _, toggle := range []string{"Expand todos", "Collapse todos"} {
		if err := tt.Click(toggle); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if after, ok := tt.Find(label); !ok || after != before {
			t.Errorf("%s moved return button: %+v -> %+v", toggle, before, after)
		}
	}
}

func TestSessionStorageErrorKeepsTranscriptBounds(t *testing.T) {
	a, tt := messageRailTester(t, 360, false, 3)
	a.messages.jump(0, s.Start, false)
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
