package desktop

import (
	"fmt"
	"slices"
	"testing"

	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSidebarPinProjectsImmediatelyAndRollsBack(t *testing.T) {
	a := testApp(t)
	session := a.state.Sessions[0]
	isPinned := func() bool {
		t.Helper()
		for _, row := range a.sidebarRows() {
			if row.Session.ID == session.ID {
				return row.Group == "group:pinned" && row.Session.Pinned
			}
		}
		t.Fatal("session disappeared from the sidebar")
		return false
	}
	if isPinned() {
		t.Fatal("new session is already pinned")
	}
	a.jobs = make(chan appJob, 1)
	a.toggleSidebarPin(session)
	a.toggleSidebarPin(session)
	if len(a.jobs) != 1 || !isPinned() || sidebarSession(t, a, session.ID).Pinned {
		t.Fatal("pending pin must appear exactly once without modifying the host snapshot")
	}
	flushDesktopJobs(t, a)
	if !isPinned() || !sidebarSession(t, a, session.ID).Pinned || len(a.sidebarUI.pendingPins) != 0 {
		t.Fatal("saved pin did not replace the pending change")
	}
	a.jobs = make(chan appJob)
	a.toggleSidebarPin(sidebarSession(t, a, session.ID))
	if !isPinned() || len(a.sidebarUI.pendingPins) != 0 {
		t.Fatal("a rejected unpin must immediately restore the confirmed row")
	}
}

func TestConversationPressMarksCurrentSessionRead(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	unread := true
	a.dispatch(contracts.UpdateSession{ID: a.sessionID, Unread: &unread})
	tt := ui.NewTester(func() {
		root := ui.Column().Style(s.Width(300), s.Height(200))
		a.acknowledgeConversationPress(root)
	}, 600, 400)
	tt.Frame()
	if !a.currentSession().Unread {
		t.Fatal("rendering the open conversation should not clear unread")
	}
	tt.ClickAt(ui.Point{X: 450, Y: 100})
	if !a.currentSession().Unread {
		t.Fatal("clicking outside the conversation should not clear unread")
	}
	tt.ClickAt(ui.Point{X: 150, Y: 100})
	if a.currentSession().Unread || a.sessionID != firstID {
		t.Fatal("clicking the open conversation should mark it read without switching")
	}
}

func TestSidebarSessionMenuOrderAndCopy(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		for _, unread := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-unread%t", language, unread), func(t *testing.T) {
				a := footerGitTestApp(t)
				if !a.send("Conversation on main", "") {
					t.Fatal("failed to start branch conversation")
				}
				id := a.sessionID
				a.apply(awaitDesktopSnapshot(t, a.service, id, func(s contracts.Snapshot) bool {
					for _, session := range s.Sessions {
						if session.ID == id {
							return session.LastOutcome == "completed"
						}
					}
					return false
				}))
				createSidebarGroup(t, a, "Research")
				pinSidebarSession(t, a, id, 1)
				a.state.Settings.General.Language = language
				a.saveSettings()
				a.selectSession(id)
				for i := range a.state.Sessions {
					if a.state.Sessions[i].ID == a.sessionID {
						a.state.Sessions[i].Unread = unread
					}
				}
				session := a.currentSession()
				tt := ui.NewTester(a.View, 1320, 880)
				tt.SetLocale(language)
				open := func() {
					t.Helper()
					if err := rightClickAccessible(tt, ui.RoleButton, session.Title); err != nil {
						t.Fatal(err)
					}
				}
				open()
				menu := tt.Menu()
				want := []string{
					a.t("Rename"), a.t("Unpin"), a.t("Move to group"),
					"-", a.t("Conversation tree"), a.t("Branch chat"), a.t("Copy"),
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
