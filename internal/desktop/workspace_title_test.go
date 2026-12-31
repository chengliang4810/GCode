package desktop

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

func TestConversationTitleInline(t *testing.T) {
	for _, split := range []bool{false, true} {
		name := "single"
		if split {
			name = "split"
		}
		t.Run(name, func(t *testing.T) {
			a := testApp(t)
			a.sidebar = false
			item := a.state.Sessions[0]
			a.selectSession(item.ID)
			tt := ui.NewTester(a.View, 1100, 760)
			defer tt.Close()
			tt.Frame()
			if split {
				a.openSessionBeside(a.state.Sessions[1].ID)
				tt.Frame()
			}
			open := func() {
				t.Helper()
				label := "Rename session " + item.Title
				if split {
					label = "Open conversation " + item.Title
				}
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.Focused("Rename session") || a.sessionID != item.ID {
					t.Fatalf("editor focus=%v, selected=%v", tt.Focused("Rename session"), a.sessionID == item.ID)
				}
			}
			open()
			tt.Type("Cancelled")
			if field, ok := tt.AccessNamed("Rename session"); !ok || field.Value == "Cancelled" || !strings.Contains(field.Value, "Cancelled") {
				t.Fatalf("pointer did not place caret: %+v", field)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.currentSession().Title != item.Title {
				t.Fatal("escape committed")
			}
			label := "Rename session " + item.Title
			if split {
				label = "Open conversation " + item.Title
			}
			if !tt.Focused(label) {
				t.Fatal("escape did not restore focus")
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if !tt.Focused("Rename session") {
				t.Fatal("keyboard did not reopen title")
			}
			tt.Type(" ")
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if a.currentSession().Title != item.Title {
				t.Fatal("empty name replaced title")
			}
			open()
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("Review cards")
			generated := "Generated title"
			a.dispatch(contracts.UpdateSession{ID: item.ID, Title: &generated})
			tt.Frame()
			if !tt.Focused("Rename session") {
				t.Fatal("title refresh interrupted edit")
			}
			captureTitlebarImage(t, name+"-editing", tt)
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if got := a.currentSession().Title; got != "Review cards" {
				t.Fatalf("saved %q", got)
			}
			item.Title = "Review cards"
			open()
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("Blur save")
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			if got := a.currentSession().Title; got != "Blur save" {
				t.Fatalf("blur saved %q", got)
			}
			snapshot := desktopSnapshot(t, a.service, item.ID)
			saved := false
			for _, row := range snapshot.Sessions {
				if row.ID == item.ID && row.Title == "Blur save" {
					saved = true
				}
			}
			if !saved {
				t.Fatal("host did not save title")
			}
			captureTitlebarImage(t, name+"-saved", tt)
		})
	}
}

func TestStackedCardsKeepOneColumn(t *testing.T) {
	a := testApp(t)
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1100, 900)
	defer tt.Close()
	tt.Frame()
	id := a.paneRegion().active
	if _, ok := a.splitPane(id, worklayout.SideBottom, a.state.Sessions[1].ID); !ok {
		t.Fatal("split failed")
	}
	tt.Frame()
	original := a.paneRegion().tree
	for _, height := range []float32{900, 490, 900} {
		tt.Resize(610, height)
		tt.Frame()
		if _, ok := tt.Find("Conversation divider"); ok != (height == 900) || a.paneRegion().tree != original {
			t.Fatalf("split at %v: divider=%t", height, ok)
		}
	}
	captureTitlebarImage(t, "stacked-narrow", tt)
}
