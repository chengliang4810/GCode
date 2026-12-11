package desktop

import (
	"runtime"
	"testing"

	"gcode/internal/design"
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

func TestCommandPaletteRowsHaveRoomAt200PercentText(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	a.paletteVisibility().Set(true)
	a.commands.tab = 2

	var textSize, smallSize float32
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme := a.palette.UI()
		theme.FontSize = design.UIFontSize * 2
		c.SetTheme(theme)
		textSize = design.TextSize(design.TextBase)
		smallSize = design.TextSize(design.TextSmall)
		a.commandPalette()
	}, 1320, 880)

	row, ok := tt.AccessByRole(ui.RoleButton, "Command: New chat")
	if !ok {
		t.Fatal("missing command palette result row")
	}
	wantRowHeight := textSize + 2*design.ResultRow().PaddingY
	if row.Bounds.H+0.01 < wantRowHeight {
		t.Fatalf("200%% text clips command row: bounds=%+v, text=%g, want height >= %g", row.Bounds, textSize, wantRowHeight)
	}
	section, ok := tt.Find("Quick Actions")
	if !ok || section.H+0.01 < max(float32(20), smallSize+6) {
		t.Fatalf("200%% text clips command section: bounds=%+v", section)
	}
	panel, ok := tt.Find("Command palette")
	if !ok {
		t.Fatal("missing command palette panel")
	}
	for _, title := range paletteTabs {
		info, ok := tt.AccessByRole(ui.RoleButton, "Command tab: "+title)
		if !ok || info.Bounds.X < panel.X || info.Bounds.X+info.Bounds.W > panel.X+panel.W {
			t.Fatalf("200%% text clips command tab %q: bounds=%+v panel=%+v", title, info.Bounds, panel)
		}
	}
}

func TestCommandPaletteEscapeRestoresOpeningFocus(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Toggle sidebar"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("Toggle sidebar") {
		t.Fatal("opening control did not receive focus")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	if !a.paletteVisibility().Peek() || !tt.Focused("Command search") {
		t.Fatalf("command palette did not take focus: open=%v", a.paletteVisibility().Peek())
	}
	tt.Key(0, ui.KeyEscape)
	if a.paletteVisibility().Peek() || !tt.Focused("Toggle sidebar") {
		t.Fatalf("Escape did not restore opening focus: open=%v", a.paletteVisibility().Peek())
	}
}

func TestCommandPaletteThreadRowsHaveRoomAt200PercentText(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	a.paletteVisibility().Set(true)
	a.commands.tab = 1
	rows := a.paletteRows()
	if len(rows) == 0 || rows[0].session == nil {
		t.Fatalf("missing recent thread row: %+v", rows)
	}
	label := "Command: " + a.paletteRowTitle(rows[0])
	if project := a.projectNameFor(rows[0].session.ProjectID); project != "" && project != "." {
		label += ", " + project
	}

	var textSize float32
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme := a.palette.UI()
		theme.FontSize = design.UIFontSize * 2
		c.SetTheme(theme)
		textSize = design.TextSize(design.TextBase)
		a.commandPalette()
	}, 1320, 880)

	row, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatalf("missing accessible thread result row %q", label)
	}
	wantRowHeight := textSize + 2*design.ResultRow().PaddingY
	if row.Bounds.H+0.01 < wantRowHeight {
		t.Fatalf("200%% text clips thread row: bounds=%+v, text=%g, want height >= %g", row.Bounds, textSize, wantRowHeight)
	}
}
