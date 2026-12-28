package desktop

import (
	"bytes"
	"encoding/json"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	"github.com/egoist/mygo/ui"
)

func TestSettingsControlsFirstFrame(t *testing.T) {
	for _, mode := range []string{"dark", "light"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.Mode = mode
			a.state.Settings.Appearance.ThemeID = "gcode-" + mode
			a.state.Settings.Appearance.MotionPreference = "full"
			tt := ui.NewTester(a.View, 900, 600)
			t.Cleanup(tt.Close)
			for range 2 {
				if err := tt.Click("Settings"); err != nil {
					t.Fatal(err)
				}
				footer, ok := tt.Find("Sidebar actions")
				if !ok || footer.Y <= 0 {
					t.Fatal("missing sidebar actions")
				}
				if _, ok := tt.Find("Settings page heading: General"); !ok {
					t.Fatal("the first frame must show General")
				}
				first := tt.Image()
				tt.Advance(300 * time.Millisecond)
				final := tt.Image()
				for y := 0; y < first.Rect.Dy(); y++ {
					// Only the footer button under the pointer may change.
					x := 0
					if y >= int(footer.Y) {
						x = int(footer.X + footer.W)
					}
					start, end := first.PixOffset(x, y), first.PixOffset(first.Rect.Max.X, y)
					if !bytes.Equal(first.Pix[start:end], final.Pix[start:end]) {
						t.Fatalf("settings changed after opening at y=%d", y)
					}
				}
				if err := tt.Click("Back to conversations"); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestSettingsEntryDuringPanelClose(t *testing.T) {
	for _, action := range []string{"during", "after", "cancel"} {
		t.Run(action, func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			a.sidebar, a.right, a.files = true, true, false
			a.state.Settings.Appearance.MotionPreference = "full"
			tt := ui.NewTester(a.View, 1320, 880)
			t.Cleanup(tt.Close)
			if err := tt.Click("Toggle right pane"); err != nil {
				t.Fatal(err)
			}
			button, ok := tt.Find("Settings")
			if !ok || !a.panelAnimating(1) {
				t.Fatal("expected a visible settings action while the workspace closes")
			}
			tt.Press(button.Center(), 0)
			tt.Frame()
			if action != "during" {
				tt.Advance(panelTweenMax)
				if a.panelAnimating(1) || a.frameColumns.Right != 0 {
					t.Fatal("holding the settings button stalled the closing panel")
				}
			}
			if action == "cancel" {
				tt.Release(ui.Point{X: 500, Y: 500})
				tt.Frame()
				if _, found := tt.Find("Tools workspace"); found || a.route != "chat" {
					t.Fatal("cancel should leave the chat visible with its workspace closed")
				}
				return
			}
			tt.Release(button.Center())
			if _, ok := tt.Find("Settings page heading: General"); !ok || a.panelAnimating(1) || a.frameColumns.Right != 0 {
				t.Fatalf("settings did not open at its final width: route=%s widths=%+v", a.route, a.frameColumns)
			}
			made := tt.Stats().Made
			tt.Advance(panelTweenMax)
			if n := tt.Stats().Made - made; n != 0 {
				t.Fatalf("built %d more nodes after entering settings", n)
			}
		})
	}
}

func TestSettingsControlsPageFrameAcrossSections(t *testing.T) {
	for _, test := range []struct {
		name          string
		width, height int
		dark, hidden  bool
	}{
		{name: "wide-light", width: 2048, height: 1230},
		{name: "wide-dark", width: 2048, height: 1230, dark: true},
		{name: "desktop-light", width: 1320, height: 880},
		{name: "desktop-dark", width: 1320, height: 880, dark: true},
		{name: "narrow-light", width: 900, height: 800},
		{name: "narrow-dark", width: 900, height: 800, dark: true},
		{name: "hidden-sidebar", width: 900, height: 800, hidden: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, _ := settingsTestApp(t)
			app.route, app.sidebar = "settings", !test.hidden
			app.state.Settings.Appearance.Mode = "Light"
			app.state.Settings.Appearance.ThemeID = "gcode-light"
			if test.dark {
				app.state.Settings.Appearance.Mode = "Dark"
				app.state.Settings.Appearance.ThemeID = "gcode-dark"
			}
			app.state.CustomProviders = []contracts.ProviderConfiguration{{Provider: model.Provider{
				ID: "page-layout", Name: "Shared layout", Protocol: model.Chat,
				BaseURL: "https://example.com/v1", Models: []model.Model{{ID: "model"}},
			}}}
			var referenceContent, referenceHeading ui.Rect
			for _, section := range app.sections() {
				app.selectSettingsSection(section)
				tt := ui.NewTester(app.View, float32(test.width), float32(test.height))
				tt.Frame()
				viewport, ok := tt.Find("Settings page viewport")
				if !ok {
					t.Fatalf("%s has no shared viewport", section)
				}
				content, ok := tt.Find("Settings page content")
				if !ok {
					t.Fatalf("%s has no shared content frame", section)
				}
				heading, ok := tt.Find("Settings page heading: " + section)
				if !ok {
					t.Fatalf("%s has no shared heading", section)
				}
				style := design.SettingsPage()
				expectedWidth := min(style.MaxWidth, viewport.W)
				expectedX := viewport.X + (viewport.W-expectedWidth)/2
				near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1 }
				if !near(content.W, expectedWidth) || !near(content.X, expectedX) ||
					!near(heading.X-content.X, style.PaddingX+style.HeadingInset) ||
					!near(heading.Y-content.Y, style.PaddingTop) {
					t.Fatalf("%s differs from the shared outer frame: viewport=%+v content=%+v heading=%+v",
						section, viewport, content, heading)
				}
				if section == "General" {
					referenceContent, referenceHeading = content, heading
				} else if !near(content.X, referenceContent.X) || !near(content.Y, referenceContent.Y) ||
					!near(content.W, referenceContent.W) || !near(heading.X, referenceHeading.X) ||
					!near(heading.Y, referenceHeading.Y) || !near(heading.H, referenceHeading.H) {
					t.Fatalf("%s does not align with General: content=%+v heading=%+v; General=%+v %+v",
						section, content, heading, referenceContent, referenceHeading)
				}
				if section == "General" || section == "Model settings" {
					writeSettingsPageFrameEvidence(t, tt, test.name, section, map[string]ui.Rect{
						"viewport": viewport, "content": content, "heading": heading,
					})
				}
			}
		})
	}
}

func writeSettingsPageFrameEvidence(t *testing.T, tt *ui.Tester, name, section string, bounds map[string]ui.Rect) {
	t.Helper()
	directory := os.Getenv("GCODE_SETTINGS_PAGE_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	suffix := "general"
	if section == "Model settings" {
		suffix = "models"
	}
	path := filepath.Join(directory, name+"-"+suffix)
	file, err := os.Create(path + ".png")
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(file, tt.Image())
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("write layout evidence: %v %v", err, closeErr)
	}
	metadata, err := json.MarshalIndent(map[string]any{
		"renderer": "MyGo Tester full App.View, not native-window or pixel-parity acceptance",
		"fixture":  "Isolated local runtime and user-defined provider; no external model requests.",
		"section":  section, "bounds": bounds,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".json", append(metadata, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
}
