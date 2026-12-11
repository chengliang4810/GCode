package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TestPhoneTokensFollowSystemTextScale(t *testing.T) {
	a := newApp()
	var got tokens
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.DynamicOn(func() float32 { return c.Preferences().TextScale }, func(_ float32) {
			got = a.phoneTokens()
		})
		ui.Box()
	}, 360, 800)
	tt.SetPreferences(ui.Preferences{TextScale: 1.5})
	tt.Frame()

	if got.Body != 19.5 || got.Label != 22.5 || got.Title != 25.5 {
		t.Fatalf("system text scale was not applied to phone tokens: body=%g label=%g title=%g", got.Body, got.Label, got.Title)
	}
}

func TestLargeSystemTextScaleKeepsSettingsAndComposerAccessible(t *testing.T) {
	t.Run("settings", func(t *testing.T) {
		a := newApp()
		a.language, a.screen = i18n.English, screenSettings
		tt := ui.NewTester(a.view, 360, 800)
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		tt.Frame()

		for _, label := range []string{a.t("Compact mode"), a.t("Haptic feedback")} {
			info, ok := tt.AccessByRole(ui.RoleSwitch, label)
			if !ok {
				t.Fatalf("system text scale hid settings switch %q: %v", label, tt.AccessAll())
			}
			if info.Bounds.H < 44 || info.Bounds.Y+info.Bounds.H > 800 {
				t.Fatalf("settings switch %q has unusable bounds at 2x: %+v", label, info.Bounds)
			}
		}
	})

	t.Run("composer", func(t *testing.T) {
		a := newApp()
		a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
		a.link.phase = phaseLive
		a.link.mirror.state = contracts.Snapshot{
			Sessions: []contracts.Session{{ID: "s1", Title: "Large type"}},
		}
		tt := ui.NewTester(a.view, 360, 800)
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		tt.Frame()

		field, ok := tt.AccessByRole(ui.RoleTextField, a.t("Message the host"))
		if !ok {
			t.Fatalf("system text scale hid the composer: %v", tt.AccessAll())
		}
		if field.Bounds.H < 44 || field.Bounds.Y+field.Bounds.H > 800 {
			t.Fatalf("composer has unusable bounds at 2x: %+v", field.Bounds)
		}
	})
}

func TestSettingsRowsExposeTheirValuesToAccessibility(t *testing.T) {
	a := newApp()
	a.language, a.screen = i18n.English, screenSettings
	tt := ui.NewTester(a.view, 360, 800)
	tt.Frame()
	for _, want := range []string{
		a.t("Paired devices") + ", " + a.t("%d/%d online", 0, 0),
		a.t("Security") + ", " + a.t("End-to-end encryption"),
		a.t("Theme") + ", " + a.t("Follow system"),
		a.t("Language") + ", " + a.t("Follow system"),
		a.t("Text size") + ", " + a.t("%d%%", 100),
	} {
		if _, ok := tt.AccessByRole(ui.RoleButton, want); !ok {
			t.Fatalf("settings row does not expose its value as one accessible name %q: %v", want, tt.AccessAll())
		}
	}

	// At a large system size the compact row may ellipsize the visual value,
	// but the same ordinary tap must still reveal the complete explanation.
	p := newApp()
	p.language, p.screen = i18n.English, screenSettings
	panel := ui.NewTester(p.view, 360, 800)
	panel.SetPreferences(ui.Preferences{TextScale: 2})
	panel.Frame()
	security, ok := panel.AccessByRole(ui.RoleButton, p.t("Security")+", "+p.t("End-to-end encryption"))
	if !ok {
		t.Fatalf("security row is not tappable at 2x: %v", panel.AccessAll())
	}
	panel.ClickAt(ui.Point{X: security.Bounds.X + security.Bounds.W/2, Y: security.Bounds.Y + security.Bounds.H/2})
	panel.Frame()
	if !panel.HasText(p.t("End-to-end encryption")) {
		t.Fatalf("opening Security did not reveal the complete value: %v", panel.Texts())
	}
}

// TestRenderLargeTextScale writes the three core destinations at the two
// acceptance widths. The images are evidence for manual inspection: Tester
// proves the native layout boxes and accessibility tree, but not Android's
// final font rasterisation. Set GCODE_TEXT_SCALE_DIR when capturing them.
func TestRenderLargeTextScale(t *testing.T) {
	dir := os.Getenv("GCODE_TEXT_SCALE_DIR")
	if dir == "" {
		t.Skip("set GCODE_TEXT_SCALE_DIR to write the large-text evidence images")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	screens := []struct {
		name string
		make func() *app
	}{
		{
			name: "settings",
			make: func() *app {
				a := newApp()
				a.language, a.screen = i18n.English, screenSettings
				return a
			},
		},
		{
			name: "list",
			make: func() *app {
				a := twoConversations()
				a.language, a.screen, a.projectID = i18n.English, screenSessions, ""
				return a
			},
		},
		{
			name: "conversation",
			make: func() *app {
				a := twoConversations()
				a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
				return a
			},
		},
	}
	shapes := []struct {
		name string
		w, h int
	}{
		{name: "portrait-360x800", w: 360, h: 800},
		{name: "landscape-800x360", w: 800, h: 360},
	}

	for _, screen := range screens {
		for _, shape := range shapes {
			screen, shape := screen, shape
			t.Run(screen.name+"/"+shape.name, func(t *testing.T) {
				a := screen.make()
				tt := ui.NewTester(a.view, float32(shape.w), float32(shape.h))
				tt.SetScale(3)
				tt.SetPreferences(ui.Preferences{TextScale: 2})
				tt.Frame()

				checkLargeTextLayout(t, tt, a, shape.w, shape.h)
				path := filepath.Join(dir, screen.name+"-"+shape.name+"-text-scale-2x.png")
				f, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tt.Image()); err != nil {
					_ = f.Close()
					t.Fatal(err)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func checkLargeTextLayout(t *testing.T, tt *ui.Tester, a *app, width, height int) {
	t.Helper()
	access := tt.AccessAll()
	for _, node := range access {
		if node.Role != ui.RoleTab || node.Offscreen || node.Bounds.W <= 0 || node.Bounds.H <= 0 {
			continue
		}
		assertLargeTextBounds(t, node.Name, node.Bounds, width, height)
	}

	switch a.screen {
	case screenSettings:
		heading, ok := tt.AccessByRole(ui.RoleHeading, a.t("Settings"))
		if !ok {
			t.Fatal("settings title is missing from accessibility tree at 2x")
		}
		tab, ok := tt.AccessByRole(ui.RoleTab, a.t("Conversations"))
		if !ok || tab.Bounds.H < 44 {
			t.Fatalf("settings navigation is missing or too short at 2x: %+v", tab)
		}
		if heading.Bounds.Y+heading.Bounds.H > tab.Bounds.Y {
			t.Fatalf("settings title reaches navigation at 2x: heading=%+v tab=%+v", heading.Bounds, tab.Bounds)
		}
	case screenSessions:
		search, ok := tt.AccessByRole(ui.RoleTextField, a.t("Search"))
		if !ok {
			t.Fatal("conversation search is missing from accessibility tree at 2x")
		}
		assertLargeTextBounds(t, search.Name, search.Bounds, width, height)
		foundProject := false
		for _, node := range access {
			if node.Role == ui.RoleButton && strings.HasPrefix(node.Name, a.t("Conversations")) {
				foundProject = true
				break
			}
		}
		if !foundProject {
			t.Fatal("conversation project row is missing from accessibility tree at 2x")
		}
	case screenTranscript:
		field, ok := tt.AccessByRole(ui.RoleTextField, a.t("Message the host"))
		if !ok || field.Bounds.H < 44 {
			t.Fatalf("composer is missing or too short at 2x: %+v", field)
		}
		assertLargeTextBounds(t, field.Name, field.Bounds, width, height)
	}
}

func assertLargeTextBounds(t *testing.T, name string, bounds ui.Rect, width, height int) {
	t.Helper()
	if bounds.X < 0 || bounds.Y < 0 ||
		bounds.X+bounds.W > float32(width) || bounds.Y+bounds.H > float32(height) {
		t.Errorf("%q escapes %dx%d window at 2x: %+v", name, width, height, bounds)
	}
}
