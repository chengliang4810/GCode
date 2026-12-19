package desktop

import (
	"context"
	"errors"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

type failingSidebarRemoval struct {
	contracts.Service
	command string
}

func (s failingSidebarRemoval) Execute(ctx context.Context, command contracts.Command) error {
	if command.Kind == s.command {
		return errors.New("could not update the conversation")
	}
	return s.Service.Execute(ctx, command)
}

func TestSidebarRemovalFailureKeepsCurrentConversation(t *testing.T) {
	for _, action := range []struct {
		name    string
		command string
		confirm bool
	}{
		{"Archive", "session.archive", false},
		{"Delete", "session.delete", true},
	} {
		t.Run(action.name, func(t *testing.T) {
			app := testApp(t)
			firstID := app.state.Sessions[0].ID
			app.selectSession(firstID)
			session := sidebarSession(t, app, firstID)
			app.service = failingSidebarRemoval{app.service, action.command}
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
