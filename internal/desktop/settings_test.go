package desktop

import (
	"context"
	"gcode/internal/assets"
	"strings"
	"testing"

	"gcode/internal/design"
	"gcode/internal/mock"
	"github.com/egoist/mygo/ui"
)

func settingsTestApp(t *testing.T) (*App, *mock.Server) {
	t.Helper()
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	backend, err := mock.New(mock.Options{Instant: true})
	if err != nil {
		t.Fatal(err)
	}
	useEnglishSettings(t, backend)
	app, err := New(backend)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	return app, backend
}

func TestThreadNamingDefaultsAndResetsToCurrentConversationModel(t *testing.T) {
	app, backend := settingsTestApp(t)
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.generalSettings() }, 900, 1000)
	if app.state.Settings.General.ThreadNamingModel != "current-model" || !tt.HasText("Current conversation model") {
		t.Fatal("thread naming does not show the current conversation model by default")
	}
	if err := tt.Click("Current conversation model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("First message"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.state.Settings.General.ThreadNamingModel != "first-message" {
		t.Fatal("first-message opt-out was lost")
	}
	if err := tt.Click("Reset thread naming"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil || snapshot.Settings.General.ThreadNamingModel != "current-model" {
		t.Fatalf("reset did not persist current-model naming: %q, %v", snapshot.Settings.General.ThreadNamingModel, err)
	}
}

func TestSettingsPagesRenderWithoutVoiceOrHorizontalOverflow(t *testing.T) {
	app, _ := settingsTestApp(t)
	for _, section := range app.sections() {
		t.Run(section, func(t *testing.T) {
			app.section = section
			app.settingsSectionSignal().Set(section)
			app.palette = design.Palette("gcode-dark", true)
			tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 600)
			defer tt.Close()
			if !tt.HasText(section) {
				t.Fatal("missing page heading")
			}
			for _, text := range tt.Texts() {
				if strings.EqualFold(text, "Voice") || strings.Contains(strings.ToLower(text), "dictation") {
					t.Fatalf("voice leaked into %s", section)
				}
				r, ok := tt.Find(text)
				if ok && r.W > 0 && (r.X < -1 || r.X+r.W > 901) {
					t.Fatalf("horizontal overflow for %q: %+v", text, r)
				}
			}
			tt.Resize(1320, 880)
			tt.Frame()
			if !tt.HasText(section) {
				t.Fatal("page missing after resize")
			}
		})
	}
}

func TestSettingsAppearanceSupportsAllOriginalPalettes(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.section = "Appearance"
	for _, variant := range design.Themes() {
		t.Run(variant.ID, func(t *testing.T) {
			app.palette = design.Palette(variant.ID, variant.Appearance == "dark")
			tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 600)
			if !tt.HasText("Light theme") || !tt.HasText("Dark theme") {
				t.Fatal("theme selectors missing")
			}
			r, ok := tt.Find("Appearance Dark")
			if !ok || r.W <= 0 || r.X < 0 || r.X+r.W > 900 {
				t.Fatalf("appearance control bounds: %+v", r)
			}
		})
	}
}

func TestSettingsTogglePersistsThroughBackend(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "General"
	app.palette = design.Palette("gcode-dark", true)
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 600)
	before := app.state.Settings.General.CompactMode
	tt.Frame()
	tt.Scroll(ui.Point{X: 700, Y: 400}, 0, 240)
	tt.Frame()
	if err := tt.Click("Toggle Compact mode"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Settings.General.CompactMode == before {
		t.Fatal("switch did not update typed backend settings")
	}
	app.state = snapshot
	tt.Frame()
	if app.state.Settings.General.CompactMode == before {
		t.Fatal("backend refresh reverted edit")
	}
}

func TestSettingsAutoExpandToolGroupsPersists(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "General"
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 760)
	if app.state.Settings.General.AutoExpandToolGroups {
		t.Fatal("tool groups should default to collapsed")
	}
	for _, want := range []bool{true, false} {
		if err := tt.Click("Toggle Auto-expand tool groups"); err != nil {
			t.Fatal(err)
		}
		snapshot, err := backend.Snapshot(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Settings.General.AutoExpandToolGroups != want {
			t.Fatalf("saved auto-expand = %t, want %t", snapshot.Settings.General.AutoExpandToolGroups, want)
		}
		app.state = snapshot
		tt.Frame()
	}
}

func TestAppearanceSelectionChangesModeAndClearsOverride(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Appearance"
	app.palette = design.Palette("gcode-dark", true)
	app.state.Settings.Appearance.Mode = "dark"
	app.state.Settings.Appearance.ThemeID = "gcode-dark"
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 600)
	if _, ok := tt.AccessByRole(ui.RoleRadioGroup, "Color scheme"); !ok {
		t.Fatal("color scheme choices are not grouped")
	}
	if dark, ok := tt.AccessByRole(ui.RoleRadio, "Appearance Dark"); !ok || !dark.Checked {
		t.Fatalf("the current dark scheme is not checked: %+v", dark)
	}
	if err := tt.Click("Appearance Light"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Settings.Appearance.Mode != "light" || snapshot.Settings.Appearance.ThemeID != "" {
		t.Fatalf("mode selection not persisted: %+v", snapshot.Settings.Appearance)
	}
	tt.Key(0, ui.KeyRight)
	if dark, ok := tt.AccessByRole(ui.RoleRadio, "Appearance Dark"); !ok || !dark.Checked || !dark.Focused {
		t.Fatalf("Right did not select and focus Dark: %+v", dark)
	}
}

// The view runs once: a color scheme switch must remake the mounted shell
// with the palette the new settings ask for, not leave the colors the
// window opened with.
func TestAppearanceModeSwitchRepaintsMountedShell(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.state.Settings.Appearance.Mode = "dark"
	app.state.Settings.Appearance.ThemeID = ""
	app.navigate("settings/Appearance")
	tt := ui.NewTester(app.View, 1100, 800)
	tt.Frame()
	brightness := func() float64 {
		img := tt.Image()
		total := 0
		for y := 300; y < 500; y += 10 {
			for x := 4; x < 60; x += 8 {
				p := img.RGBAAt(x, y)
				total += int(p.R) + int(p.G) + int(p.B)
			}
		}
		return float64(total)
	}
	if !app.palette.Dark {
		t.Fatal("the fixture did not open dark")
	}
	dark := brightness()
	if err := tt.Click("Appearance Light"); err != nil {
		t.Fatal(err)
	}
	// saveSettings resolves the new theme before the backend round trip.
	if app.palette.Dark || app.theme == nil || app.theme.Dark {
		t.Fatal("a color scheme switch kept the palette it opened with")
	}
	tt.Frame()
	if light := brightness(); light < dark+1500 {
		t.Fatalf("the mounted shell did not repaint light: brightness %g -> %g", dark, light)
	}
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil || snapshot.Settings.Appearance.Mode != "light" {
		t.Fatalf("mode = %q, err = %v", snapshot.Settings.Appearance.Mode, err)
	}
	if choice, ok := tt.AccessByRole(ui.RoleRadio, "Appearance Light"); !ok || !choice.Checked {
		t.Fatalf("the remade shell does not show the new scheme: %+v", choice)
	} else if !choice.Focused {
		t.Fatalf("the remade shell lost the keyboard focus: %+v", choice)
	}
	// The same path leads back to dark.
	if err := tt.Click("Appearance Dark"); err != nil {
		t.Fatal(err)
	}
	if !app.palette.Dark {
		t.Fatal("a color scheme switch back did not restore the dark palette")
	}
	tt.Frame()
	if darkChoice, ok := tt.AccessByRole(ui.RoleRadio, "Appearance Dark"); !ok || !darkChoice.Checked || !darkChoice.Focused {
		t.Fatalf("the remade shell does not show the dark scheme: %+v", darkChoice)
	}
}

// A width dragged on a slider saves on every step; those saves must not
// remake the shell under the pointer.
func TestTranscriptWidthSaveKeepsTheShellMounted(t *testing.T) {
	app, _ := settingsTestApp(t)
	tt := ui.NewTester(app.View, 900, 700)
	tt.Frame()
	if app.appearanceRevision == nil {
		t.Fatal("the appearance signal did not mount")
	}
	revision := app.appearanceRevision.Peek()
	app.state.Settings.Appearance.TranscriptWidth += 16
	app.saveSettings()
	tt.Frame()
	if app.appearanceRevision.Peek() != revision {
		t.Fatal("a transcript width save remade the shell")
	}
}

// An accent switch follows the same path as a color scheme: the mounted
// shell remakes with the new accent and keeps the keyboard on the choice.
func TestAppearanceAccentSwitchRepaintsMountedShell(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.state.Settings.Appearance.Mode = "dark"
	app.state.Settings.Appearance.Accent = "theme"
	app.navigate("settings/Appearance")
	tt := ui.NewTester(app.View, 1100, 1000)
	tt.Frame()
	before := app.palette.Accent
	if err := tt.Click("Orange"); err != nil {
		t.Fatal(err)
	}
	if app.palette.Accent == before {
		t.Fatal("an accent switch kept the color it opened with")
	}
	tt.Frame()
	choice, ok := tt.AccessByRole(ui.RoleRadio, "Orange")
	if !ok || !choice.Checked || !choice.Focused {
		t.Fatalf("the remade shell does not show the new accent: %+v", choice)
	}
}

func TestAppearanceAccentArrowsSelectAndPersistColor(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Appearance"
	app.state.Settings.Appearance.Accent = "theme"
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 900)
	if _, ok := tt.AccessByRole(ui.RoleRadioGroup, "Accent color"); !ok {
		t.Fatal("accent choices are not grouped")
	}
	choice, ok := tt.AccessByRole(ui.RoleRadio, "Theme default")
	if !ok || !choice.Checked {
		t.Fatalf("theme default is not checked: %+v", choice)
	}
	tt.ClickAt(ui.Point{X: choice.Bounds.X + choice.Bounds.W/2, Y: choice.Bounds.Y + choice.Bounds.H/2})
	for range 2 {
		tt.Key(0, ui.KeyRight)
	}
	if orange, ok := tt.AccessByRole(ui.RoleRadio, "Orange"); !ok || !orange.Checked || !orange.Focused {
		t.Fatalf("arrow keys did not select and focus Orange: %+v", orange)
	}
	snapshot, err := backend.Snapshot(t.Context())
	if err != nil || snapshot.Settings.Appearance.Accent != "orange" {
		t.Fatalf("saved accent = %q, err = %v", snapshot.Settings.Appearance.Accent, err)
	}
}

func TestShortcutRecorderCapturesNativeKeysAndPersists(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Shortcuts"
	app.palette = design.Palette("gcode-dark", true)
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 600)
	if err := tt.Click("Edit shortcut for New session"); err != nil {
		t.Fatal(err)
	}
	if !app.shortcutRecording() {
		t.Fatal("recorder did not activate")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Frame()
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Settings.Shortcuts[0].Keys != "Mod+Shift+P" {
		t.Fatalf("recorded %q", snapshot.Settings.Shortcuts[0].Keys)
	}
	if app.shortcutRecording() {
		t.Fatal("recorder did not settle")
	}
}

func TestShortcutRecorderRejectsDuplicatesAndEscapeCancels(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.section = "Shortcuts"
	app.palette = design.Palette("gcode-dark", true)
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 600)
	if err := tt.Click("Edit shortcut for New session"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	if !app.shortcutRecording() || app.state.Settings.Shortcuts[0].Keys != "Mod+N" {
		t.Fatal("duplicate changed keybinding")
	}
	tt.Key(0, ui.KeyEscape)
	if app.shortcutRecording() {
		t.Fatal("Escape failed to cancel recording")
	}
}

func TestThemeImportDialogUsesBackendPreviewAndLibrary(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Appearance"
	app.palette = design.Palette("gcode-dark", true)
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 1800)
	if err := tt.Click("Add theme"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Add a theme") {
		t.Fatal("import modal did not open")
	}
	if err := tt.Click("Theme source path"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/themes/github.json")
	if err := tt.Click("Analyze theme"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Import selected") {
		t.Fatalf("analysis did not return preview: %v", tt.Texts())
	}
	if err := tt.Click("Import selected"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.ThemeLibrary) != 1 {
		t.Fatalf("library has %d entries", len(snapshot.ThemeLibrary))
	}
	if tt.HasText("Add a theme") {
		t.Fatal("successful import did not close modal")
	}
	if err := tt.Click("Remove theme " + snapshot.ThemeLibrary[0].ID); err != nil {
		t.Fatal(err)
	}
	snapshot, err = backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.ThemeLibrary) != 0 {
		t.Fatal("Remove did not update backend library")
	}
}

func TestPersistedShortcutIsUsedAndRecorderSuppressesGlobalActions(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.section = "Shortcuts"
	app.route = "settings"
	app.palette = design.Palette("gcode-dark", true)
	app.state.Settings.Shortcuts[0].Keys = "Mod+Shift+P"
	app.saveSettings()
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.registerSettingsShortcuts()
		app.settingsView()
	}, 900, 600)
	tt.Key(ui.Cmd, ui.KeyN)
	if app.route != "settings" {
		t.Fatal("old default shortcut still active")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	if app.route != "chat" {
		t.Fatal("persisted shortcut not active")
	}
	app.route = "settings"
	tt.Frame()
	if err := tt.Click("Edit shortcut for New session"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	if app.paletteVisibility().Peek() {
		t.Fatal("global command palette shortcut stole recorder input")
	}
}

func TestFontPickerFiltersAndPersistsSelection(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Appearance"
	app.palette = design.Palette("gcode-dark", true)
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 1800)
	if err := tt.Click("Choose Interface font"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Search fonts") {
		t.Fatal("font search did not open")
	}
	tt.Type("font-that-does-not-exist")
	if !tt.HasText("No matching fonts") {
		t.Fatal("font picker did not filter unavailable names")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Geist Mono")
	if err := tt.Click("Select Interface font Geist Mono"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Settings.Appearance.Font != "Geist Mono" {
		t.Fatalf("selected font = %q", snapshot.Settings.Appearance.Font)
	}
	if tt.HasText("Search fonts") {
		t.Fatal("font popup did not close after selection")
	}
}

func TestNotificationChildrenFollowParentAvailability(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Notifications"
	app.palette = design.Palette("gcode-dark", true)
	app.state.Settings.Notifications.Sound = false
	app.state.Settings.Notifications.Completion = true
	app.state.Settings.Notifications.Enabled = false
	app.state.Settings.Notifications.WhenFocused = false
	app.saveSettings()
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 900)
	_ = tt.Click("Toggle Task completed")
	_ = tt.Click("Toggle Only when in the background")
	if !app.state.Settings.Notifications.Completion || app.state.Settings.Notifications.WhenFocused {
		t.Fatal("disabled child changed its preference")
	}
	if err := tt.Click("Toggle Desktop notifications"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Toggle Session sounds"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Toggle Task completed"); err != nil {
		t.Fatal(err)
	}
	before := app.state.Settings.Notifications.WhenFocused
	if err := tt.Click("Toggle Only when in the background"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	n := snapshot.Settings.Notifications
	if !n.Enabled || !n.Sound || n.Completion || n.WhenFocused == before {
		t.Fatal("notification preferences did not persist independently")
	}
}

func TestFilesAutosaveOnlyShowsOriginalDelayChoices(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Files"
	app.palette = design.Palette("gcode-dark", true)
	app.state.Settings.Files.Autosave = false
	app.saveSettings()
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 900, 600)
	if tt.HasText("Autosave delay") || tt.HasText("Line numbers") {
		t.Fatal("unavailable or non-reference control is visible")
	}
	if err := tt.Click("Toggle Autosave"); err != nil {
		t.Fatal(err)
	}
	if trigger, ok := tt.AccessByRole(ui.RolePopUpButton, "Choose Autosave delay"); !ok || trigger.Value != "900 ms" {
		t.Fatalf("autosave trigger does not expose its unit: %+v", trigger)
	}
	if err := tt.Click("Choose Autosave delay"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("1.5 s") || !tt.HasText("600 ms") || tt.HasText("10000 ms") {
		t.Fatal("autosave options differ from the reference")
	}
	if option, ok := tt.AccessByRole(ui.RoleListItem, "1.5 s"); !ok || !option.Selectable {
		t.Fatalf("autosave option does not expose the displayed unit: %+v", option)
	}
	if err := tt.Click("600 ms"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Settings.Files.AutosaveDelay != 600 {
		t.Fatal("autosave selection did not persist")
	}
}
