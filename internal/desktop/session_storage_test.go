package desktop

import (
	"errors"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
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
