package desktop

import (
	"encoding/json"
	"errors"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/projection"
	"gcode/internal/remote/wire"
	"github.com/egoist/mygo/ui"
)

func TestSessionStorageErrorVisibleInBothConversationPanes(t *testing.T) {
	for _, pane := range []string{"main", "side"} {
		for _, theme := range []string{"gcode-light", "gcode-dark"} {
			t.Run(pane+"/"+theme, func(t *testing.T) {
				app := testApp(t)
				app.selectSession(app.state.Sessions[0].ID)
				session := app.currentSession()
				session.StorageError = "original data root is offline"
				for i := range app.state.Sessions {
					if app.state.Sessions[i].ID == session.ID {
						app.state.Sessions[i] = session
					}
				}
				app.state.Messages[session.ID] = nil
				holdDesktopJobs(t, app)
				app.palette = design.Palette(theme, theme == "gcode-dark")
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(app.palette.UI())
					if pane == "main" {
						app.chatView(chatPaneFrame(app, 900))
					} else {
						app.sideTranscript(session.ID)
					}
				}, 900, 600)
				if !tt.HasText("Conversation data is unavailable") || !tt.HasText(session.StorageError) {
					t.Fatalf("offline history looks empty instead of unavailable: %v", tt.Texts())
				}
				if err := tt.Click("Close dialog"); err != nil {
					t.Fatal(err)
				}
				if tt.HasText("Retry loading conversation") {
					t.Fatal("closing the dialog left its retry action visible")
				}
				if err := tt.Click("Conversation data is unavailable"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("Retry loading conversation"); err != nil {
					t.Fatal(err)
				}

				retry := finishQueued[contracts.RetrySessionStorage](t, app, errors.New("original data root is still offline"))
				if retry.SessionID != session.ID {
					t.Fatalf("incorrect retry session: %s", retry.SessionID)
				}
				recovered := contracts.CloneSnapshot(app.state)
				if !tt.HasText("Conversation data is unavailable") {
					t.Fatal("failed retry hid the storage error")
				}
				for i := range recovered.Sessions {
					if recovered.Sessions[i].ID == session.ID {
						recovered.Sessions[i].StorageError = ""
					}
				}
				recovered.Revision++
				app.apply(recovered)
				tt.Frame()
				if tt.HasText("Conversation data is unavailable") {
					t.Fatal("the recovered authoritative snapshot retained the storage error")
				}
			})
		}
	}
}

func TestSessionStorageWaitDuringStreamingAndAfterStop(t *testing.T) {
	for _, pane := range []string{"main", "side"} {
		for _, theme := range []string{"gcode-light", "gcode-dark"} {
			t.Run(pane+"/"+theme, func(t *testing.T) {
				a := testApp(t)
				id := a.state.Sessions[0].ID
				a.selectSession(id)
				holdDesktopJobs(t, a)
				a.state.Sessions[0].Status = contracts.Working
				a.state.Settings.Appearance.ReduceMotion = true
				a.state.Runs = []contracts.Run{{SessionID: id, ID: "turn", Status: contracts.RunStatusRunning}}
				a.state.Messages[id] = []contracts.Message{{ID: "reply", SessionID: id, Role: "assistant", TurnID: "turn", Streaming: true, Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: "Already received"}}}}
				a.palette = design.Palette(theme, theme == "gcode-dark")
				tt := ui.NewTester(func() {
					ui.Current().SetTheme(a.palette.UI())
					if pane == "main" {
						a.chatView(chatPaneFrame(a, 480))
					} else {
						a.sideTranscript(id)
					}
				}, 480, 600)
				var encoder wire.Encoder
				update := func(waiting bool) {
					t.Helper()
					next := contracts.CloneSnapshot(a.state)
					next.Revision++
					next.Sessions[next.SessionIndex(id)].WaitingForStorage = waiting
					event := contracts.Event{Kind: contracts.EventSessionUpdated, SessionID: id, Revision: next.Revision,
						Update: projection.SelectSections(next, []contracts.Domain{contracts.DomainSessions}, nil)}
					if pane == "side" {
						frame, err := encoder.Encode(event)
						if err != nil {
							t.Fatal(err)
						}
						body, err := json.Marshal(frame)
						if err != nil {
							t.Fatal(err)
						}
						var decoded wire.Frame
						if err := json.Unmarshal(body, &decoded); err != nil {
							t.Fatal(err)
						}
						event = decoded.Native()
					}
					a.applyEvent(event)
					tt.Frame()
				}
				const active = "Host disk full. Free space to resume."
				const pending = "Host disk full. Waiting to save."
				update(true)
				if countExactLabels(tt.Texts(), active) != 1 || !tt.HasText("Already received") || tt.HasText("Retry loading conversation") {
					t.Fatalf("pending write was not visible next to the streamed text: %v", tt.Texts())
				}
				update(false)
				if tt.HasText(active) || !tt.HasText("Already received") {
					t.Fatalf("stream did not recover in place: %v", tt.Texts())
				}
				next := contracts.CloneSnapshot(a.state)
				next.Revision++
				next.Sessions[next.SessionIndex(id)].Status = contracts.Idle
				next.Sessions[next.SessionIndex(id)].WaitingForStorage = true
				next.Messages[id][0].Streaming = false
				next.Runs[0].Status = contracts.RunStatusInterrupted
				a.apply(next)
				tt.Frame()
				if countExactLabels(tt.Texts(), pending) != 1 || a.sessionRunInFlight(id) || tt.HasText(active) {
					t.Fatalf("pending save restarted the stopped run: %v", tt.Texts())
				}
				update(false)
				if tt.HasText(pending) {
					t.Fatal("pending save notice did not clear")
				}
			})
		}
	}
}
