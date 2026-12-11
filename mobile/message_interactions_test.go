package main

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

func TestMessageBodyTapLeavesCopyClosedAndMarkdownLinksOpen(t *testing.T) {
	for name, dark := range map[string]bool{"light": false, "dark": true} {
		t.Run(name, func(t *testing.T) {
			a := twoMessages(t)
			a.link.mirror.state.Messages["s1"][1].Blocks[0].Text = "Open [the guide](https://example.test/guide)."
			tt := ui.NewTester(func() { a.view() }, 420, 860)
			tt.SetDark(dark)
			tt.Frame()

			body := copyMessageEntry(t, tt, a, "GCode")
			tt.ClickAt(ui.Point{X: body.X + body.W/2, Y: body.Y + body.H/2})
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleMenuItem, a.t("Copy message")); ok {
				t.Fatalf("a plain body tap opened the copy menu: %v", tt.AccessAll())
			}

			clickMarkdownLink(t, tt, "Open the guide.", "the guide")
			if got := tt.OpenedURLs(); len(got) != 1 || got[0] != "https://example.test/guide" {
				t.Fatalf("the Markdown link opened %q", got)
			}
		})
	}
}

func TestMessageCopyExposesContextMenuToAssistiveTechnology(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	group, ok := tt.AccessByRole(ui.RoleGroup, a.t("GCode")+" "+a.t("Message"))
	if !ok || !group.Focusable || group.HasPopup != ui.PopupMenu {
		t.Fatalf("message does not expose a focusable copy menu: %+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Copy message")+": "+a.t("GCode")+" "+a.t("Message")); ok {
		t.Fatal("a message exposes a persistent copy button instead of its context menu")
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuItem, a.t("Copy message")); ok {
		t.Fatal("the copy menu is open before an assistive action")
	}
}

func clickMarkdownLink(t *testing.T, tt *ui.Tester, line, label string) {
	t.Helper()
	bounds, ok := tt.Find(line)
	index := strings.Index(line, label)
	if !ok || index < 0 {
		t.Fatalf("missing link %q in rendered line %q", label, line)
	}
	style := s.FontSize(phoneTokens(ui.LightTheme()).Label)
	prefix := ui.ShapeText(line[:index], style, 0).Width
	width := ui.ShapeText(label, style, 0).Width
	tt.ClickAt(ui.Point{X: bounds.X + prefix + width/2, Y: bounds.Y + bounds.H/2})
}
