package desktop

import (
	"fmt"
	"math"
	"testing"

	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func TestSidebarFooterSettingsAndUpdates(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		for _, size := range []struct {
			width, height int
			sidebar       float32
			dark          bool
		}{{900, 600, 264, false}, {1320, 900, 400, false}, {900, 600, 264, true}, {1320, 900, 400, true}} {
			t.Run(fmt.Sprintf("%s-%dx%d-dark=%v", language, size.width, size.height, size.dark), func(t *testing.T) {
				a := testApp(t)
				a.state.Settings.General.Language = language
				a.state.Settings.Appearance.Mode = "light"
				a.state.Settings.Appearance.ThemeID = "gcode-light"
				if size.dark {
					a.state.Settings.Appearance.Mode = "dark"
					a.state.Settings.Appearance.ThemeID = "gcode-dark"
				}
				a.saveSettings()
				a.sidebarWidth = size.sidebar
				checks := 0
				a.checkForUpdates = func() { checks++ }
				tt := ui.NewTester(a.View, float32(size.width), float32(size.height))
				tt.SetLocale(language)
				labels := []string{"Settings", "Usage statistics", "Devices", "Check for updates…"}
				var previous ui.Rect
				for i, label := range labels {
					button, ok := tt.Find(a.t(label))
					if !ok || button.W != design.Controls().IconButtonSize || button.H != design.Controls().IconButtonSize || button.X < 0 || button.X+button.W > size.sidebar || button.Y+button.H > float32(size.height) {
						t.Fatalf("missing or overflowing footer action %q: %+v", label, button)
					}
					if i == 0 && math.Abs(float64(button.X-12)) > 1 {
						t.Fatalf("footer must start at left inset: %+v", button)
					}
					if i > 0 {
						currentGap := button.X - previous.X - previous.W
						if button.Y != previous.Y || math.Abs(float64(currentGap-design.Sidebar().FooterGap)) > 1 {
							t.Fatalf("footer spacing/order differs at %q: previous=%+v current=%+v gap=%v", label, previous, button, currentGap)
						}
					}
					previous = button
				}

				if checks != 0 {
					t.Fatal("rendering checked for updates")
				}
				if err := tt.Click(a.t("Check for updates…")); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if checks != 1 {
					t.Fatalf("one update click called the updater %d times", checks)
				}
				if err := tt.Click(a.t("Settings")); err != nil {
					t.Fatal(err)
				}
				if a.route != "settings" {
					t.Fatal("footer settings did not navigate")
				}
			})
		}
	}
}

func TestSidebarFooterUpdateStatus(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := testApp(t)
		a.state.Settings.General.Language = i18n.Chinese
		a.state.Settings.Appearance.Mode = "light"
		a.state.Settings.Appearance.ThemeID = "gcode-light"
		if dark {
			a.state.Settings.Appearance.Mode = "dark"
			a.state.Settings.Appearance.ThemeID = "gcode-dark"
		}
		a.saveSettings()
		a.checkForUpdates = func() {}
		var ctx *ui.Context
		tt := ui.NewTester(func() { ctx = ui.Current(); a.View() }, 900, 600)
		tt.SetLocale(i18n.Chinese)
		var initial ui.Rect
		for i, state := range []struct {
			busy           bool
			release, label string
		}{
			{false, "", "检查更新…"},
			{true, "", "正在检查更新…"},
			{false, "v1.2.3", "发现新版本 v1.2.3"},
			{false, "", "检查更新…"},
		} {
			ctx.Post(func() { a.updateStatus.Set(UpdateStatus{Checking: state.busy, Version: state.release}) })
			tt.Frame()
			rect, ok := tt.Find(state.label)
			if !ok || i > 0 && rect != initial {
				t.Fatalf("%q bounds=%v found=%v, initial=%v", state.label, rect, ok, initial)
			}
			initial = rect
			frame := tt.Image()
			x, y := int(rect.X+rect.W), int(rect.Y)
			if badge := frame.RGBAAt(x-4, y+4) != frame.RGBAAt(x+2, y+4); badge != (state.release != "") {
				t.Fatalf("%q badge=%v", state.label, badge)
			}
		}
	}
}

func TestSidebarFooterOpensPairing(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 900, 600)
	if err := tt.Click(a.t("Devices")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.sidebarUI.pairingVisibility().Peek() || a.route == "settings" {
		t.Fatalf("devices action did not open pairing over the current page: %q", a.route)
	}
}

func TestSidebarFooterWithoutUpdater(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 900, 600)
	if _, ok := tt.Find(a.t("Check for updates…")); !ok {
		t.Fatal("footer update action must always be visible")
	}
	if a.checkForUpdates != nil {
		t.Fatal("fixture unexpectedly has an updater")
	}
}
