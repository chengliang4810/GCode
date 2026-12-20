package main

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestComposerSendTouchKeepsKeyboardFocusThroughRelease(t *testing.T) {
	draft := ui.NewSignal("")
	var sent []string
	tt := ui.NewTester(func() {
		k := phoneTokens(ui.Current().Theme())
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			ui.TextAreaBase(draft).Key("draft").Style(s.Grow(1)).Label("Message")
			composerAction(k, "Send", "arrow-up", composerActionOptions{
				circle: true,
				action: func() { sent = append(sent, draft.Peek()) },
			})
		})
	}, 360, 800)
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("One tap")
	button, ok := tt.AccessByRole(ui.RoleButton, "Send")
	if !ok {
		t.Fatal("missing Send")
	}
	x, y := button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2
	tt.FingerDown(ui.Point{X: x, Y: y})
	if !tt.Focused("Message") {
		t.Fatal("touching Send dismissed the input focus before the tap completed")
	}
	tt.FingerUp(ui.Point{X: x, Y: y})
	if len(sent) != 1 || sent[0] != "One tap" {
		t.Fatalf("one tap sent %q", sent)
	}
}
