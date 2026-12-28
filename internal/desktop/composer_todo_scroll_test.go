package desktop

import (
	"testing"

	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTodoScrollFadesActualPixelsAtOverflowEdges(t *testing.T) {
	scroll := ui.NewScrollState()
	contentHeight := ui.NewSignal(float32(300))
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.Root().Style(s.Background(s.RGB(0, 0, 255)))
		controlTodoScroll(scroll, 100).Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(contentHeight.Get), s.NoShrink(true), s.Background(s.RGB(255, 0, 0)))
		})
	}, 100, 100)
	tt.Frame()
	red := func(y int) uint32 {
		r, _, _, _ := tt.Image().At(20, y).RGBA()
		return r
	}
	check := func(top, bottom bool) {
		t.Helper()
		if red(50) < 60000 {
			t.Fatal("fade dimmed the center of the scroll viewport")
		}
		if (red(1) < 10000) != top || (red(98) < 10000) != bottom {
			t.Fatalf("wrong overflow fades: Y=%g MaxY=%g top=%d bottom=%d", scroll.Y(), scroll.MaxY(), red(1), red(98))
		}
	}
	check(false, true)
	// The first frame publishes scroll geometry. The next paints its mask.
	scroll.ScrollTo(scroll.X(), 100)
	tt.Frame()
	tt.Frame()
	check(true, true)
	for _, prefs := range []ui.Preferences{{HighContrast: true}, {ReduceTransparency: true}} {
		tt.SetPreferences(prefs)
		tt.Frame()
		check(false, false)
		tt.SetPreferences(ui.Preferences{})
		tt.Frame()
		check(true, true)
		if scroll.Y() != 100 {
			t.Fatalf("changing accessibility preference moved scroll offset to %g", scroll.Y())
		}
	}
	scroll.ScrollTo(scroll.X(), scroll.MaxY())
	tt.Frame()
	tt.Frame()
	check(true, false)
	contentHeight.Set(100)
	tt.Frame()
	tt.Frame()
	check(false, false)
}

func TestTodoScrollSurvivesCollapseAndConversationNavigation(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	session := a.currentSession()
	a.state.Messages[session.ID] = []contracts.Message{{ID: "write", Role: "assistant", Blocks: []contracts.Block{
		progressBlock("todos", testTodos(60, 30)),
	}}}
	a.state.Revision++
	state := a.todoPanel("main", session.ID)
	state.expanded, state.earlier, state.later = true, true, true
	visible := true
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		if visible {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End)).Children(func() { a.todoTray(session, "main") })
		}
	}, 600, 600)
	tt.Frame()
	tt.Frame()
	state.scroll.ScrollTo(state.scroll.X(), 180)
	tt.Frame()
	offset := state.scroll.Y()
	if offset <= 0 {
		t.Fatal("fixture did not overflow")
	}
	if err := tt.Click("Collapse todos"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Expand todos"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if state.scroll.Y() != offset {
		t.Fatal("collapsing discarded the reading position")
	}
	visible = false
	tt.Frame()
	visible = true
	tt.Frame()
	if state.scroll.Y() != offset {
		t.Fatal("conversation navigation discarded the reading position")
	}
}
