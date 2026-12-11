package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// The wide shape puts the list beside the open conversation, and the bar still
// belongs to the window: it sits on the bottom edge, full width, and the
// composer stands above it. This is the geometry the layout promises in the
// three widths a landscape phone arrives at — the shape evidence's 800 DIP, the
// 762 DIP window the OPPO hands the app while it letterboxes it, and the
// narrowest width that still counts as wide (phoneTokens.WideAt).
//
// Headless frames pass here and the device still pushed the bar off screen
// (docs/investigations/mobile-baocode-2026-12-01/after.md §5): this holds the
// layout to its promise, not the device to it.
func TestTheWideScreenKeepsTheBarOnTheWindow(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h int
	}{
		{"800x360", 800, 360},
		{"762x360", 762, 360},
		{"600x360", 600, 360},
	} {
		t.Run(size.name, func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{
				ID: "s1", Title: "Fix the build",
			}}}
			a.openSession = "s1"
			a.projectID = unassignedProjectID
			a.screen = screenTranscript
			tt := ui.NewTester(func() { a.view() }, size.w, size.h)
			tt.Frame()
			// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			k := phoneTokens()

			// Two panes: the list still shows the conversation the right
			// pane has open, which a narrow screen would have replaced.
			seen := 0
			for _, text := range tt.Texts() {
				if text == "Fix the build" {
					seen++
				}
			}
			if seen < 2 {
				t.Fatalf("the conversation's name appears %d time(s): the list and the pane are not both on screen", seen)
			}
			first, ok := tt.AccessByRole(ui.RoleTab, a.t("Conversations"))
			if !ok {
				t.Fatalf("no destination bar: %v", tt.Texts())
			}
			last, ok := tt.AccessByRole(ui.RoleTab, a.t("My settings"))
			if !ok {
				t.Fatalf("no destination bar: %v", tt.Texts())
			}
			if first.Bounds.X != 0 || last.Bounds.X+last.Bounds.W != float32(size.w) {
				t.Errorf("the bar spans %g..%g of %d DIP", first.Bounds.X, last.Bounds.X+last.Bounds.W, size.w)
			}
			if got := last.Bounds.Y + last.Bounds.H; got != float32(size.h) {
				t.Errorf("the bar's bottom is at %g DIP in a %d DIP window", got, size.h)
			}
			if last.Bounds.H != k.NavHeight {
				t.Errorf("the bar is %g DIP tall, want %g", last.Bounds.H, k.NavHeight)
			}
			composer, ok := tt.AccessByRole(ui.RoleTextField, "")
			if !ok {
				t.Fatalf("no composer: %v", tt.Texts())
			}
			if bottom := composer.Bounds.Y + composer.Bounds.H; bottom > first.Bounds.Y {
				t.Errorf("the composer ends at %g DIP, below the bar's top %g", bottom, first.Bounds.Y)
			}
		})
	}
}
