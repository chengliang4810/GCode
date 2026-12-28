package desktop

import (
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/storage"
	"github.com/egoist/mygo/ui"
)

func dragSidebarToHeading(t *testing.T, tt *ui.Tester, title, heading string, lower bool) {
	t.Helper()
	tt.Advance(time.Second)
	source, ok := tt.AccessByRole(ui.RoleButton, title)
	target, found := tt.AccessByRole(ui.RoleListItem, heading)
	if !ok || !found || source.Offscreen || target.Offscreen || source.Bounds.Y <= target.Bounds.Y {
		t.Fatalf("cannot drag %q (%v) up to %q (%v)", title, source.Bounds, heading, target.Bounds)
	}
	start := source.Bounds.Center()
	end := target.Bounds.Center()
	if lower {
		end.Y += target.Bounds.H / 4
	} else {
		end.Y -= target.Bounds.H / 4
	}
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X, Y: start.Y - 8})
	tt.MoveTo(end)
	tt.Release(end)
	tt.Frame()
}

func TestSidebarGroupedDragToHeaderInsertsFirst(t *testing.T) {
	for _, tc := range []struct {
		name, mode       string
		collapsed, empty bool
	}{
		{"expanded", "light", false, false},
		{"collapsed", "dark", true, false},
		{"empty", "light", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			group := createSidebarGroup(t, a, "Research")
			members := a.visibleSessions()
			if !tc.empty {
				for i, member := range members {
					order := len(members) - i
					a.dispatch(contracts.UpdateSession{ID: member.ID, GroupID: &group, GroupOrder: &order})
				}
			}
			id := addDesktopSession(t, a, a.projectID, "Move into research")
			settings := a.state.Settings
			settings.SidebarGrouping = "grouped"
			settings.Appearance.Mode = tc.mode
			a.dispatch(contracts.UpdateSettings{Settings: &settings})
			tt := ui.NewTester(a.View, 900, 700)
			defer tt.Close()
			if tc.collapsed {
				if err := tt.Click("Research"); err != nil {
					t.Fatal(err)
				}
				if !a.expanded["session-group:"+group] {
					t.Fatal("group did not collapse")
				}
			}
			dragSidebarToHeading(t, tt, "Move into research", "Research", false)
			if got := sidebarSession(t, a, id); got.GroupID != group || got.GroupOrder != 0 || got.Pinned {
				t.Fatalf("drop persisted group=%q order=%d pinned=%t, want %q at 0 unpinned", got.GroupID, got.GroupOrder, got.Pinned, group)
			}
			if !tc.empty {
				for i, member := range members {
					if got := sidebarSession(t, a, member.ID); got.GroupID != group || got.GroupOrder != len(members)-i {
						t.Fatalf("member %s moved to group %q order %d", member.Title, got.GroupID, got.GroupOrder)
					}
				}
			}
		})
	}
}

func TestSidebarGroupHeaderUsesFullMemberOrder(t *testing.T) {
	var a App
	a.state.Settings.SidebarGrouping = "grouped"
	a.state.SessionGroups = []contracts.SessionGroup{{ID: "g", Title: "Research"}}
	now := time.Now()
	a.state.Sessions = []contracts.Session{
		{ID: "pin", GroupID: "g", Pinned: true},
		{ID: "archived", GroupID: "g", Archived: true},
		{ID: "child", GroupID: "g", ParentSessionID: "a"},
		{ID: "b", GroupID: "g", GroupOrder: 1, UpdatedAt: now},
		{ID: "a", GroupID: "g", GroupOrder: 1, UpdatedAt: now},
		{ID: "shown", Title: "Match", GroupID: "g", GroupOrder: 2, UpdatedAt: now.Add(time.Hour)},
	}
	a.search = "Match"
	rows := a.sidebarRows()
	if got := sessionRows(rows); len(got) != 1 || got[0].ID != "shown" {
		t.Fatal("expected only the matching member to be visible")
	}
	if id, target, after, ok := a.sidebarGroupDrop(rows, 0); !ok || id != "g" || target != "a" || after {
		t.Fatalf("header destination group=%q target=%q after=%t ok=%t", id, target, after, ok)
	}
}

func TestSidebarTimelineDragPreservesPinsAcrossRestart(t *testing.T) {
	for _, half := range []string{"upper", "lower"} {
		t.Run(half, func(t *testing.T) {
			a := testApp(t)
			id := addDesktopSession(t, a, a.projectID, "Recent pin")
			pinSidebarSession(t, a, id, 4)
			tt := ui.NewTester(a.View, 1320, 880)
			if err := tt.Click("Sidebar view options"); err != nil {
				t.Fatal(err)
			}
			if err := tt.ChooseMenuItem("Recently updated"); err != nil {
				t.Fatal(err)
			}
			before := desktopSnapshot(t, a.service)
			rows := sessionRows(a.sidebarRows())
			if before.Settings.SidebarGrouping != "timeline" || len(rows) != 3 || rows[0].ID != id || rows[2].Pinned {
				t.Fatal("expected a pin and two ordinary conversations in the timeline")
			}
			check := func(service contracts.Service) {
				t.Helper()
				after := desktopSnapshot(t, service)
				for _, want := range before.Sessions {
					i := after.SessionIndex(want.ID)
					if i < 0 {
						t.Fatalf("lost conversation %q", want.Title)
					}
					if got := after.Sessions[i]; got.Pinned != want.Pinned || got.PinOrder != want.PinOrder {
						t.Errorf("%q pin changed from (%t, %d) to (%t, %d)", want.Title, want.Pinned, want.PinOrder, got.Pinned, got.PinOrder)
					}
				}
			}
			dragSidebarToHeading(t, tt, rows[2].Title, "Today", half == "lower")
			check(a.service)
			tt.Close()
			a.Close()
			if before.Runtime == nil || before.Runtime.DataDirectory == "" {
				t.Fatal("missing isolated test storage directory")
			}
			store, err := storage.Open(storage.Options{Directory: before.Runtime.DataDirectory})
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			core, err := host.Open(host.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			defer core.Close()
			check(core)
		})
	}
}

func TestSidebarTimelinePinMenuAndExplicitReorder(t *testing.T) {
	a := testApp(t)
	recent := addDesktopSession(t, a, a.projectID, "Recent pin")
	pinSidebarSession(t, a, recent, 4)
	settings := a.state.Settings
	settings.SidebarGrouping = "timeline"
	a.dispatch(contracts.UpdateSettings{Settings: &settings})
	tt := ui.NewTester(a.View, 900, 700)
	defer tt.Close()
	rows := a.sidebarRows()
	last := rows[len(rows)-1].Session
	if last.ID == "" || last.Pinned {
		t.Fatal("missing ordinary conversation")
	}
	// Check the command boundary even when the timeline has no drag gesture.
	a.reorderSidebarRows(rows, []int{len(rows) - 1}, 0)
	if sidebarSession(t, a, last.ID).Pinned {
		t.Fatal("timeline accepted a reorder command")
	}
	if err := rightClickAccessible(tt, ui.RoleButton, last.Title); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Pin"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !sidebarSession(t, a, last.ID).Pinned || a.sidebarUI.revealID != "" {
		t.Fatal("timeline menu did not pin and reveal the conversation")
	}
	if got := a.sidebarRows(); got[len(got)-1].Session.ID != last.ID {
		t.Fatal("pinning moved a conversation out of time order")
	}
	if err := tt.Click("Sidebar view options"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("By group"); err != nil {
		t.Fatal(err)
	}
	dragSidebarToHeading(t, tt, "Recent pin", "Pinned", false)
	if got := sidebarSession(t, a, recent); !got.Pinned || got.PinOrder != 0 || a.visibleSessions()[0].ID != recent {
		t.Fatalf("explicit pin sort failed after switching views: pinned=%t order=%d", got.Pinned, got.PinOrder)
	}
}
