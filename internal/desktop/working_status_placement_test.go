package desktop

import (
	"testing"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

// The status moves from the waiting trailer to the activity group header as
// soon as the turn starts working. Both must occupy the same place: the user
// sees one status line that changes its words, not a line that jumps.
func TestWorkingStatusKeepsItsPlaceWhenThinkingStarts(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			a.state.Settings.Appearance.Mode = mode
			a.state.Settings.Appearance.ReduceMotion = true
			session := a.sessionID
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == session {
					a.state.Sessions[i].Status = contracts.Working
				}
			}
			a.state.Runs = append(a.state.Runs, contracts.Run{ID: "run-1", SessionID: session, Status: contracts.RunStatusRunning, StartedAt: time.Now().UTC()})
			user := contracts.Message{ID: "u1", SessionID: session, Role: "user",
				Blocks: []contracts.Block{{ID: "p1", Kind: "text", Text: "看一下状态行"}}}
			reply := contracts.Message{ID: "r1", SessionID: session, Role: "assistant", Streaming: true, TurnID: "run-1"}
			a.state.Messages[session] = []contracts.Message{user, reply}
			tt := ui.NewTester(a.View, 700, 600)
			tt.Frame()
			tt.Advance(time.Second)
			waiting, ok := tt.Find("Waiting for the model…")
			if !ok {
				t.Fatalf("missing waiting status: %v", tt.Texts())
			}
			a.applyEvent(contracts.Event{Kind: "message.delta", Revision: a.state.Revision + 1, SessionID: session,
				MessageID: "r1", BlockKind: "reasoning", Text: "先看一下状态行的位置"})
			tt.Advance(time.Second)
			thinking, ok := tt.Find("Thinking…")
			if !ok {
				t.Fatalf("missing thinking status: %v", tt.Texts())
			}
			if waiting.X != thinking.X || waiting.Y != thinking.Y {
				t.Fatalf("status moved from %+v to %+v", waiting, thinking)
			}
		})
	}
}
