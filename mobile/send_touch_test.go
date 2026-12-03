package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestComposerSendTouchKeepsKeyboardFocusThroughRelease(t *testing.T) {
	var draft string
	var sent []string
	tt := ui.NewTester(func(c *ui.Context) {
		k := phoneTokens(c.Theme())
		ui.Row(c).FillWidth().Children(func() {
			ui.TextAreaBase(c.Key("draft"), &draft).Grow(1).Label("Message")
			composerAction(c.Key("send"), k, "Send", "arrow-up", composerActionOptions{
				circle: true,
				action: func() { sent = append(sent, draft) },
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
	tt.FingerDown(x, y)
	if !tt.Focused("Message") {
		t.Fatal("touching Send dismissed the input focus before the tap completed")
	}
	tt.FingerUp(x, y)
	if len(sent) != 1 || sent[0] != "One tap" {
		t.Fatalf("one tap sent %q", sent)
	}
}
