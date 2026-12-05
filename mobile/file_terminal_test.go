package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFileTerminalNarrowThemeControls(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newApp()
		a.fileProjectID, a.fileDir = "project", "nested"
		a.fileTerminal = &fileTerminal{visible: true, output: "\x1b[32mhost output\x1b[0m", problem: a.t("Terminal disconnected.")}
		tt := ui.NewTester(a.filesView, 320, 540)
		tt.SetDark(dark)
		tt.Frame()
		for _, label := range []string{"nested", "host output", a.t("Terminal input"), a.t("Terminal disconnected.")} {
			if _, ok := tt.Find(label); !ok {
				t.Errorf("dark=%v: terminal page is missing %q", dark, label)
			}
		}
	}
}
