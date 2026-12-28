package desktop

import (
	"context"
	"image/png"
	"os"
	"testing"

	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestSettingsSchemesSearchAndSelect(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.route, app.sidebar = "settings", true
	app.selectSettingsSection("Color schemes")
	tt := ui.NewTester(app.View, 1100, 740)
	tt.Frame()
	if path := os.Getenv("GCODE_SCHEME_EVIDENCE"); path != "" {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if !tt.HasText("Aquarium") {
		t.Fatal("missing schemes")
	}
	if err := tt.Click("Search themes"); err != nil {
		t.Fatal(err)
	}
	tt.Type("ayu")
	tt.Frame()
	if tt.HasText("Aquarium") || !tt.HasText("Ayu Dark") || !tt.HasText("Ayu Light") {
		t.Fatal("theme search did not filter both groups")
	}
	if err := tt.Click("Ayu Light"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := snapshot.Settings.Appearance
	if p.LightThemeID != "base46-ayu_light" || p.Mode != "light" || p.ThemeID != "" {
		t.Fatalf("did not persist selected theme: %+v", p)
	}
}

func TestAllBase46SchemesResolve(t *testing.T) {
	catalog := design.Schemes()
	if len(catalog) != 77 {
		t.Fatal(len(catalog))
	}
	seen := map[string]bool{}
	for _, s := range catalog {
		p := design.Palette(s.ID, s.Dark)
		if seen[s.ID] || p.ID != s.ID || p.Dark != s.Dark || p.Background != s.Swatches[0] || p.Text != s.Swatches[5] || p.Accent != s.Swatches[1] {
			t.Errorf("incorrect palette %s", s.ID)
		}
		seen[s.ID] = true
	}
}

func TestSettingsSchemeChineseNavigation(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.route, app.sidebar = "settings", true
	app.state.Settings.General.Language = "zh-CN"
	app.selectSettingsSection("Appearance")
	tt := ui.NewTester(app.View, 1100, 740)
	tt.SetLocale("zh-CN")
	tt.Frame()
	if err := tt.Click("浏览配色方案"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("深色模式主题") || !tt.HasText("浅色模式主题") {
		t.Fatal("missing localized groups")
	}
	if path := os.Getenv("GCODE_SCHEME_EVIDENCE"); path != "" {
		f, err := os.Create(path + "-zh.png")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}
