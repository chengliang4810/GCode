package desktop

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Information scent: a search result says where it lives, not only what it is
// called. A screen reader hears the same project or branch a sighted reader
// sees in the row's subtitle, so relevance can be judged without opening it.
func TestPaletteResultCarriesWhereTheMatchLives(t *testing.T) {
	a := testApp(t)
	addDesktopSession(t, a, a.projectID, "Fix authentication redirects")
	a.toggleCommandPalette()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	tt.Type("authentication")
	tt.Frame()
	var found string
	for _, info := range tt.AccessAll() {
		if strings.HasPrefix(info.Name, "Command: ") && strings.Contains(strings.ToLower(info.Name), "authentication") {
			found = info.Name
			break
		}
	}
	if found == "" {
		t.Fatalf("no result row in the tree: %v", tt.AccessAll())
	}
	if !strings.Contains(found, "Project") {
		t.Fatalf("the result does not say where it lives: %q", found)
	}
}

// Semantic distance: the words people use reach the page that holds the
// setting, instead of forcing them to learn the page's own name first.
func TestPaletteFindsSettingsByEverydayWords(t *testing.T) {
	for _, tc := range []struct{ query, section string }{
		{"font size", "Appearance"},
		{"text size", "Appearance"},
		{"dark", "Appearance"},
		{"字号", "Appearance"},
		{"notification", "Notifications"},
		{"快捷键", "Shortcuts"},
		{"language", "General"},
	} {
		a := testApp(t)
		a.toggleCommandPalette()
		a.paletteQuery = tc.query
		a.refreshPaletteSearch()
		found := false
		for _, row := range a.paletteRows() {
			if row.settingsSection == tc.section {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach the %s settings page", tc.query, tc.section)
		}
	}
}

func TestPaletteSettingsRowOpensItsPage(t *testing.T) {
	a := testApp(t)
	a.toggleCommandPalette()
	a.paletteQuery = "font size"
	a.refreshPaletteSearch()
	var row paletteRow
	for _, r := range a.paletteRows() {
		if r.settingsSection == "Appearance" {
			row = r
			break
		}
	}
	if row.settingsSection == "" {
		t.Fatal("no Appearance row for font size")
	}
	a.activatePalette(row)
	if a.route != "settings" || a.section != "Appearance" {
		t.Fatalf("the row opened %q/%q, want settings/Appearance", a.route, a.section)
	}
}

// The same scent a sighted reader needs: two conversations called "New
// conversation" are told apart by the project shown beside the title.
func TestPaletteThreadRowShowsItsProject(t *testing.T) {
	a := testApp(t)
	addDesktopSession(t, a, a.projectID, "Fix authentication redirects")
	a.toggleCommandPalette()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	tt.Type("authentication")
	tt.Frame()
	row, ok := tt.AccessNamed("Command: Fix authentication redirects, Project")
	if !ok {
		t.Fatalf("thread row missing: %v", tt.Texts())
	}
	found := false
	for _, text := range tt.Texts() {
		if text == "Project" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the project is not drawn in the palette: %v", tt.Texts())
	}
	if row.Bounds.W <= 0 {
		t.Fatal("the row has no width")
	}
}
