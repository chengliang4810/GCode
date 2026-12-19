package desktop

import (
	"errors"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSidebarRemovalFailureKeepsCurrentConversation(t *testing.T) {
	for _, action := range []struct {
		name    string
		confirm bool
	}{
		{"Archive", false},
		{"Delete", true},
	} {
		t.Run(action.name, func(t *testing.T) {
			app := testApp(t)
			firstID := app.state.Sessions[0].ID
			app.selectSession(firstID)
			session := sidebarSession(t, app, firstID)
			holdDesktopJobs(t, app)
			tester := ui.NewTester(app.View, 900, 600)
			if err := rightClickAccessible(tester, ui.RoleButton, session.Title); err != nil {
				t.Fatal(err)
			}
			if err := tester.ChooseMenuItem(action.name); err != nil {
				t.Fatal(err)
			}
			if action.confirm {
				if err := tester.Click(action.name); err != nil {
					t.Fatal(err)
				}
			}
			failure := errors.New("could not update the conversation")
			if action.confirm {
				finishQueued[contracts.DeleteSession](t, app, failure)
			} else {
				finishQueued[contracts.ArchiveSession](t, app, failure)
			}
			app.jobs = nil
			tester.Frame()
			if err := tester.Click("Dismiss"); err != nil {
				t.Fatal(err)
			}
			if app.route != "chat" || app.sessionID != session.ID {
				t.Fatalf("failed %s opened %s/%s, want chat/%s", action.name, app.route, app.sessionID, session.ID)
			}
			if sidebarSession(t, app, session.ID).Archived {
				t.Fatal("failed removal archived the conversation")
			}
		})
	}
}
