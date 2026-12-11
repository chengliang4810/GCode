package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLoopbackPreviewStaysInConversation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := twoMessages(t)
		a.link.mirror.state.Messages["s1"][1].Blocks[0].Text = "Open [local page](http://localhost:3000)."
		tt := ui.NewTester(func() { a.view() }, 360, 740)
		tt.SetDark(dark)
		tt.Frame()
		clickMarkdownLink(t, tt, "Open local page.", "local page")
		tt.Frame()
		if len(tt.OpenedURLs()) != 0 || !tt.HasText(a.t("Page preview")) || a.loopback.Peek() == nil {
			t.Fatalf("local link did not open an in-app preview: %v", tt.Texts())
		}
		if err := tt.Click(a.t("Done")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.loopback.Peek() != nil || a.openSession != "s1" {
			t.Fatal("closing the preview did not return to the same conversation")
		}
	}
}
