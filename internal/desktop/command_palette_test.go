package desktop

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestCommandPaletteFourTabsAndSourceSections(t *testing.T) {
	a := fileProjectApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	for i := range 5 {
		addDesktopSession(t, a, a.projectID, fmt.Sprintf("Project topic %d", i))
	}
	a.workspace.OpenFile(a.projectID + ":internal/layout.go")
	a.toggleCommandPalette()
	rows := a.paletteRows()
	if len(rows) == 0 || rows[0].section != "Recent Files" || rows[0].file == nil || rows[0].file.ID != a.projectID+":internal/layout.go" {
		t.Fatalf("recent opened file order: %+v", rows)
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.section]++
		if row.session != nil && (row.session.ID == a.sessionID || row.session.Archived || row.session.ParentSessionID != "") {
			t.Fatal("invalid recent thread")
		}
		if row.glyph != "" && assets.Icon(row.glyph) == nil {
			t.Fatalf("missing original icon %s", row.glyph)
		}
	}
	if counts["Quick Actions"] != 5 || counts["Recent Threads"] != 5 {
		t.Fatalf("source empty All grouping: %+v", counts)
	}
	tt := ui.NewTester(a.View, 1320, 880)
	panel, ok := tt.Find("Command palette")
	if !ok || panel.W != 560 || panel.Y != 200 {
		t.Fatalf("source palette geometry: %+v", panel)
	}
	for _, row := range a.paletteRows() {
		if bounds, visible := tt.Find("Command: " + row.title); visible && (bounds.X < panel.X+8 || bounds.X+bounds.W > panel.X+panel.W-8) {
			t.Fatalf("row escapes 8px gutters: %+v panel %+v", bounds, panel)
		}
	}
	for i, tab := range paletteTabs {
		tt.Key(ui.Ctrl, ui.Key1+ui.Key(i))
		if a.commands.tab != i {
			t.Fatalf("digit tab %s did not switch", tab)
		}
	}
	tt.Key(0, ui.KeyTab)
	if a.commands.tab != 0 {
		t.Fatal("Tab did not wrap")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if a.commands.tab != 3 {
		t.Fatal("Shift Tab did not wrap")
	}
	if err := tt.Click("Command tab: Commands"); err != nil {
		t.Fatal(err)
	}
	tt.Type("settings")
	if a.paletteQuery != "settings" {
		t.Fatal("tab click lost search focus")
	}
	tt.Key(0, ui.KeyEnter)
	if a.paletteVisibility().Peek() || a.route != "settings" {
		t.Fatalf("command activation: %s", a.route)
	}
}
func TestCommandPaletteContentSearchAndThemeAction(t *testing.T) {
	a := fileProjectApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.toggleCommandPalette()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Key(ui.Ctrl, ui.Key4)
	tt.Type("SidebarWidth")
	rows := a.paletteRows()
	if len(rows) == 0 || rows[0].section != "In Files" || rows[0].line == 0 {
		t.Fatalf("content preview missing: %+v", rows)
	}
	tt.Key(0, ui.KeyEnter)
	if a.paletteVisibility().Peek() || a.workspace.ActiveKind() != "file" {
		t.Fatal("content result did not open file")
	}
	a.toggleCommandPalette()
	tt.Frame()
	tt.Type("Switch to")
	tt.Key(0, ui.KeyEnter)
	if !a.paletteVisibility().Peek() {
		t.Fatal("theme action dismissed palette")
	}
	mode := a.state.Settings.Appearance.Mode
	if mode != "light" && mode != "dark" {
		t.Fatal("theme action did not change preference")
	}
	tt.Key(0, ui.KeyEscape)
	if a.paletteVisibility().Peek() {
		t.Fatal("Escape did not close palette")
	}
	tt.Frame()
	if a.commands.cancel != nil {
		t.Fatal("dismissed palette retained search subscription")
	}
}
func TestCommandPaletteSearchRanksMetadataAndIncludesArchived(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	thirdID := addDesktopSession(t, a, a.projectID, "Third conversation")
	a.paletteQuery = "third project"
	a.commands.tab = 1
	rows := a.paletteRows()
	if len(rows) != 1 || rows[0].session.ID != thirdID {
		t.Fatalf("cross-field word matching: %+v", rows)
	}
	id := addDesktopSession(t, a, a.projectID, "needle")
	a.dispatch(contracts.Command{Kind: "session.archive", ID: id, Enabled: true})
	a.paletteQuery = "needle"
	rows = a.paletteRows()
	if len(rows) != 1 || rows[0].session.ID != id {
		t.Fatal("archived thread absent from global search")
	}
	a.paletteQuery = "a"
	a.paletteVisibility().Set(true)
	a.sessionID = firstID
	a.refreshPaletteSearch()
	if len(a.commands.result.Files) > 0 || len(a.commands.result.Content) > 0 {
		t.Fatal("single-character palette searched workspace")
	}
}
func TestCommandPaletteEvidence(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, tab := range []int{0, 1, 2, 3} {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			a.state.Settings.Appearance.Mode = "light"
			if dark {
				a.state.Settings.Appearance.Mode = "dark"
			}
			a.refreshBackground()
			a.toggleCommandPalette()
			a.commands.tab = tab
			if tab == 3 {
				a.paletteQuery = "layout"
				a.refreshPaletteSearch()
			}
			tt := ui.NewTester(a.View, 1320, 880)
			name := "light"
			if dark {
				name = "dark"
			}
			captureWorkbenchAudit(t, tt, "palette-"+name+"-"+strings.ToLower(paletteTabs[tab]))
		}
	}
}

// The palette's rows keep their corners concentric with the panel they sit
// in: the inner radius is the panel's radius minus the padding between them,
// on the 4 px step the shared spacing uses.
func TestCommandPaletteRowRadiiStayConcentricWithThePanel(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		padding float32
		radius  float32
	}{
		{"tab row", 6, paletteTabRadius},
		{"result row", 8, design.ResultRow().CommandRadius},
		{"footer chip", 7, paletteChipRadius},
	} {
		// The inner radius may not exceed the derived one: a larger corner
		// would bulge past the outer corner it sits in.
		derived := paletteRadius - testCase.padding
		want := float32(4) * float32(math.Floor(float64(derived)/4))
		if testCase.radius != want {
			t.Errorf("%s radius %g, want %g (panel %g − padding %g)",
				testCase.name, testCase.radius, want, paletteRadius, testCase.padding)
		}
	}
}
