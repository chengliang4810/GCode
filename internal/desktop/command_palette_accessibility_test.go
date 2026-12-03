package desktop

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommandPaletteTabsExposeTheirKeyboardShortcuts(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	a.toggleCommandPalette()
	tt := ui.NewTester(a.View, 1320, 880)

	wantModifier := "Ctrl+"
	if runtime.GOOS == "darwin" {
		wantModifier = "⌘"
	}
	for i, title := range paletteTabs {
		name := "Command tab: " + title
		info, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("missing accessible command tab %q", name)
		}
		want := wantModifier + string(rune('1'+i))
		if info.KeyShortcuts != want {
			t.Errorf("command tab %q exposes shortcut %q, want %q", name, info.KeyShortcuts, want)
		}
	}
}
