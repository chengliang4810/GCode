package desktop

import (
	"errors"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestSidebarReorderCoversUnderlyingTitle(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			first, second := a.state.Sessions[0], a.state.Sessions[1]
			pinSidebarSession(t, a, first.ID, 1)
			pinSidebarSession(t, a, second.ID, 2)
			a.state.Settings.Appearance.Mode = mode
			a.state.Settings.Appearance.ThemeID = "gcode-" + mode
			a.rebuildAppearanceTheme()
			tt := ui.NewTester(a.View, 1200, 800)
			t.Cleanup(tt.Close)
			tt.Advance(time.Second)
			if a.palette.Dark != (mode == "dark") {
				t.Fatalf("expected %s appearance", mode)
			}
			top, ok := tt.AccessByRole(ui.RoleButton, first.Title)
			bottom, found := tt.AccessByRole(ui.RoleButton, second.Title)
			if !ok || !found || bottom.Bounds.Y <= top.Bounds.Y {
				t.Fatal("missing pinned conversations")
			}
			// Move the copy's empty leading slot across the first title.
			inset := design.Sidebar().ConversationTextInset
			contrast := func() uint8 {
				img := tt.Image()
				low, high := uint8(255), uint8(0)
				center := int(top.Bounds.Center().Y)
				left := int(top.Bounds.X + inset)
				for y := center - 6; y < center+6; y++ {
					for x := left; x < left+int(inset/2); x++ {
						g := img.RGBAAt(x, y).G
						low, high = min(low, g), max(high, g)
					}
				}
				return high - low
			}
			before := contrast()
			start := bottom.Bounds.Center()
			tt.Press(start, 0)
			tt.MoveTo(ui.Point{X: start.X, Y: start.Y - 8})
			tt.MoveTo(ui.Point{X: start.X + inset*.75, Y: top.Bounds.Center().Y})
			tt.Advance(150 * time.Millisecond)
			if covered := contrast(); before < 60 || covered > 20 {
				t.Fatalf("underlying title contrast before=%d under drag=%d", before, covered)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Release(start)
			if a.visibleSessions()[0].ID != first.ID || a.sessionID != "" {
				t.Fatal("cancelled drag reordered or opened a conversation")
			}
		})
	}
}

func TestSidebarArchiveClosesRowGap(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		app := testApp(t)
		first, second := app.state.Sessions[0], app.state.Sessions[1]
		app.selectSession(second.ID)
		tt := ui.NewTester(app.View, 1200, 800)
		t.Cleanup(tt.Close)
		tt.SetReduceMotion(reduced)
		tt.Advance(time.Second)
		row := func(title string) ui.Rect {
			t.Helper()
			info, ok := tt.AccessByRole(ui.RoleButton, title)
			if !ok {
				t.Fatalf("missing conversation %s", title)
			}
			return info.Bounds
		}
		if row(first.Title).Y > row(second.Title).Y {
			first, second = second, first
		}
		top, before := row(first.Title), row(second.Title)
		app.dispatch(contracts.ArchiveSession{ID: first.ID, Enabled: true})
		tt.Frame()
		if _, shown := tt.AccessByRole(ui.RoleButton, first.Title); shown {
			t.Fatal("archived row can still be activated")
		}
		tt.Advance(55 * time.Millisecond)
		mid := row(second.Title)
		tt.Advance(250 * time.Millisecond)
		end := row(second.Title)
		if end.Y != top.Y || mid.Y >= before.Y || mid.Y < end.Y || (mid.Y == end.Y) != reduced {
			t.Fatalf("reduced=%t, top=%v remaining=%v -> %v -> %v", reduced, top, before, mid, end)
		}
	}
}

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
