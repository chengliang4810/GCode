package desktop

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func TestSessionTreeDesktopSwitchSideChatAndFork(t *testing.T) {
	for _, shape := range []struct {
		width, height float32
		dark          bool
	}{{900, 660, false}, {1366, 768, true}} {
		t.Run(fmt.Sprint(shape.width), func(t *testing.T) {
			a := testApp(t)
			id := a.state.Sessions[0].ID
			settings := a.state.Settings
			settings.Appearance.Mode = "light"
			if shape.dark {
				settings.Appearance.Mode = "dark"
				settings.General.Language = i18n.Chinese
			}
			desktopExecute(t, a.service, contracts.Command{Kind: "settings.update", Settings: &settings})
			a.palette = design.Palette("gcode-"+settings.Appearance.Mode, shape.dark)
			for i, prompt := range []string{"Read the module", "Explain the session manager"} {
				desktopExecute(t, a.service, contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: id, ModelID: "local/assistant", Text: prompt}})
				a.apply(awaitDesktopSnapshot(t, a.service, id, func(s contracts.Snapshot) bool {
					return s.Sessions[0].Status == contracts.Idle && len(s.Messages[id]) == 2*(i+1)
				}))
			}
			a.selectSession(id)
			tt := ui.NewTesterWith(a.View, shape.width, shape.height, ui.TesterOptions{Dark: shape.dark})
			defer tt.Close()
			tt.SetLocale(i18n.Native(settings.General.Language))
			tt.Frame()
			open := func() {
				t.Helper()
				if _, ok := tt.AccessByRole(ui.RoleButton, a.currentSession().Title); !ok {
					if err := tt.Click(a.t("Toggle sidebar")); err != nil {
						t.Fatal(err)
					}
					tt.Advance(time.Second)
				}
				if err := rightClickAccessible(tt, ui.RoleButton, a.currentSession().Title); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem(a.t("Conversation tree")); err != nil {
					t.Fatalf("%v: %v", err, tt.Menu())
				}
				tt.Advance(time.Second)
				if !a.sessionTree.visible.Peek() || a.sessionTree.failure.Peek() != "" {
					t.Fatalf("open: %s", a.sessionTree.failure.Peek())
				}
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%v: %s %v", err, a.sessionTree.failure.Peek(), tt.Texts())
				}
				tt.Frame()
			}
			open()
			if row, ok := tt.AccessByRole(ui.RoleButton, a.t("Switch to this message")); !ok || !row.Disabled {
				t.Fatal("current message should be selected")
			}
			click("Read the module")
			click(a.t("Switch to this message"))
			if a.sessionTree.visible.Peek() || len(a.state.Messages[id]) != 1 || len(desktopSnapshot(t, a.service, id).Messages[id]) != 1 {
				t.Fatalf("switch did not select the first message: %s", a.sessionTree.failure.Peek())
			}
			open()
			click("Explain the session manager")
			click(a.t("Side chat"))
			if a.sessionTree.visible.Peek() || a.sessionID != id || !slices.ContainsFunc(a.state.Sessions, func(session contracts.Session) bool { return session.ParentSessionID == id && session.SideChat }) {
				t.Fatalf("missing side chat: %s", a.sessionTree.failure.Peek())
			}
			open()
			click("Explain the session manager")
			click(a.t("Branch from here"))
			if a.sessionID == id || a.sessionTree.visible.Peek() || !a.currentSession().TopLevel() {
				t.Fatalf("branch not opened: %s", a.sessionTree.failure.Peek())
			}
			if got := desktopSnapshot(t, a.service, a.sessionID).Messages[a.sessionID]; len(got) != 3 || contracts.MessageText(got[2]) != "Explain the session manager" {
				t.Fatalf("wrong branch: %v", got)
			}
		})
	}
}
