package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/i18n"
	"gcode/internal/storage"
)

func TestPhoneAutoLandscapeSwitch(t *testing.T) {
	dir := t.TempDir()
	previousPath := appPath
	appPath = func(mygo.PathName) (string, error) { return dir, nil }
	t.Cleanup(func() { appPath = previousPath })

	a := newApp()
	a.language, a.screen = i18n.Chinese, screenSettings
	tt := ui.NewTester(a.view, 360, 800)
	for _, want := range []mygo.Orientation{mygo.OrientationPortrait, mygo.OrientationAny} {
		info, found := tt.AccessByRole(ui.RoleSwitch, "自动横屏")
		if !found || info.Checked != (want == mygo.OrientationPortrait) {
			t.Fatalf("unexpected switch state before tap: %+v", info)
		}
		box := info.Bounds
		tt.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
		tt.Frame()
		if got := a.phone.prefs.orientations(); got != want {
			t.Fatalf("orientation after tap = %v, want %v", got, want)
		}
		if err := storage.WriteJSON(filepath.Join(dir, "appearance.json"), a.phone.prefs); err != nil {
			t.Fatal(err)
		}
		restored := newApp()
		if !restored.restorePhonePreferences() || restored.phone.prefs.orientations() != want {
			t.Fatalf("restored preferences = %+v, want orientation %v", restored.phone.prefs, want)
		}
	}
}

func TestPhoneCompactModeDefaultsOffAndRestoresAppearance(t *testing.T) {
	dir := t.TempDir()
	previousPath := appPath
	appPath = func(mygo.PathName) (string, error) { return dir, nil }
	t.Cleanup(func() { appPath = previousPath })

	a := newApp()
	if a.restorePhonePreferences() || a.compactMode {
		t.Fatal("a fresh app has compact mode enabled")
	}
	a.language, a.screen = i18n.Chinese, screenSettings
	tt := ui.NewTester(a.view, 360, 800)
	for _, enable := range []bool{true, false, true} {
		switchInfo, found := tt.AccessByRole(ui.RoleSwitch, "紧凑模式")
		if !found || switchInfo.Checked == enable {
			t.Fatalf("compact mode switch before change = %+v, want checked=%v", switchInfo, !enable)
		}
		box := switchInfo.Bounds
		tt.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
		tt.Frame()
		if a.compactMode != enable || a.phone.prefs.CompactMode != enable {
			t.Fatalf("app compact=%v, saved preference=%v, want %v", a.compactMode, a.phone.prefs.CompactMode, enable)
		}
	}

	path := filepath.Join(dir, "appearance.json")
	a.phone.prefs.Font, a.phone.prefs.NoHaptics = 110, true
	if err := storage.WriteJSON(path, a.phone.prefs); err != nil {
		t.Fatal(err)
	}
	restored := newApp()
	if !restored.restorePhonePreferences() || !restored.compactMode ||
		restored.fontPercent() != 110 || !restored.phone.prefs.NoHaptics {
		t.Fatalf("restored preferences = %+v", restored.phone.prefs)
	}
	if err := os.WriteFile(path, []byte(`{"fontPercent":110,"noHaptics":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	restored = newApp()
	if !restored.restorePhonePreferences() || restored.compactMode {
		t.Fatal("missing compactMode preference did not default to off")
	}
}
