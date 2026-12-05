package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLoopbackPreviewStaysInConversation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := twoMessages(t)
		a.link.mirror.state.Messages["s1"][1].Blocks[0].Text = "Open [local page](http://localhost:3000)."
		tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 360, 740)
		tt.SetDark(dark)
		tt.Frame()
		if err := tt.Click("local page"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if len(tt.OpenedURLs()) != 0 || !tt.HasText(a.t("Page preview")) || a.loopback == nil {
			t.Fatalf("local link did not open an in-app preview: %v", tt.Texts())
		}
		if err := tt.Click(a.t("Done")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.loopback != nil || a.openSession != "s1" {
			t.Fatal("closing the preview did not return to the same conversation")
		}
	}
}
