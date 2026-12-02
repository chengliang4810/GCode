package desktop

import (
	"fmt"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestConversationPressMarksCurrentSessionRead(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	unread := true
	a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: a.sessionID, Unread: &unread}})
	tt := ui.NewTester(func(c *ui.Context) {
		root := ui.Column(c).Size(300, 200)
		a.acknowledgeConversationPress(c, root)
	}, 600, 400)
	tt.Frame()
	if !a.currentSession().Unread {
		t.Fatal("rendering the open conversation should not clear unread")
	}
	tt.ClickAt(450, 100)
	if !a.currentSession().Unread {
		t.Fatal("clicking outside the conversation should not clear unread")
	}
	tt.ClickAt(150, 100)
	if a.currentSession().Unread || a.sessionID != "chat-0" {
		t.Fatal("clicking the open conversation should mark it read without switching")
	}
}

func TestSidebarSessionMenuOrderAndCopy(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		for _, unread := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-unread%t", language, unread), func(t *testing.T) {
				a := testApp(t, "default")
				a.state.Settings.General.Language = language
				a.selectSession("chat-0")
				for i := range a.state.Sessions {
					if a.state.Sessions[i].ID == a.sessionID {
						a.state.Sessions[i].Unread = unread
					}
				}
				session := a.currentSession()
				tt := ui.NewTester(a.View, 1320, 880)
				open := func() {
					t.Helper()
					if err := rightClickAccessible(tt, ui.RoleButton, session.Title); err != nil {
						t.Fatal(err)
					}
				}
				a.state.Settings.General.CallTrajectoryEnabled = true
				open()
				menu := tt.Menu()
				want := []string{
					a.t("Rename"), a.t("Unpin"), a.t("Move to group"),
					"-", a.t("Branch chat"), a.t("Copy"), a.t("Call trajectory"),
					"-", a.t("Archive"), "-", a.t("Delete"),
				}
				if !slices.Equal(menu, want) {
					t.Fatalf("menu = %v, want %v", menu, want)
				}
				tt.CloseMenu()
				for _, copy := range []struct{ label, want string }{
					{"Copy title", session.Title},
					{"Copy session ID", session.ID},
					{"Copy session link", (contracts.PromptReference{Kind: "session", ID: session.ID, Label: session.Title}).Markdown()},
					{"Copy branch", session.Branch},
				} {
					open()
					if err := tt.ChooseMenuItem(a.t("Copy"), a.t(copy.label)); err != nil {
						t.Fatal(err)
					}
					if got := tt.Clipboard(); got != copy.want {
						t.Fatalf("%s copied %q, want %q", copy.label, got, copy.want)
					}
				}
			})
		}
	}
}
