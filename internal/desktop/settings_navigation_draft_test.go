package desktop

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPrivacyDraftCommitsWhenSettingsSectionChanges(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Privacy"
	app.state.Settings.Privacy.Enabled = true
	app.state.Settings.Privacy.Secrets = true
	tester := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(app.palette.UI())
		app.settingsView(c)
	}, 900, 1200)
	if err := tester.Click("One sensitive word per line"); err != nil {
		t.Fatal(err)
	}
	tester.Type("NAVIGATION_SECRET")
	app.selectSettingsSection("General")
	tester.Frame()
	snapshot, err := backend.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Settings.Privacy.Words) != 1 || snapshot.Settings.Privacy.Words[0] != "NAVIGATION_SECRET" {
		t.Fatalf("privacy draft was lost on section change: %+v", snapshot.Settings.Privacy.Words)
	}
}

func TestPrivacyDraftRemainsEditableAfterValidationFails(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Privacy"
	app.state.Settings.Privacy.Enabled, app.state.Settings.Privacy.Secrets = true, true
	view := ui.NewTester(func(c *ui.Context) { app.settingsView(c) }, 900, 1200)
	if err := view.Click("One sensitive word per line"); err != nil {
		t.Fatal(err)
	}
	invalid := strings.Repeat("x", 257)
	view.Type(invalid)
	app.selectSettingsSection("General")
	view.Frame()
	state, err := backend.Snapshot(t.Context())
	if err != nil || len(state.Settings.Privacy.Words) != 0 || app.privacyWordsDraft.text != invalid {
		t.Fatalf("invalid text was saved or discarded: words=%v draft=%q err=%v", state.Settings.Privacy.Words, app.privacyWordsDraft.text, err)
	}
	app.selectSettingsSection("Privacy")
	view.Frame()
	if err := view.Click("One sensitive word per line"); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Cmd, ui.KeyA)
	view.Type("VALID_SECRET")
	app.selectSettingsSection("General")
	state, err = backend.Snapshot(t.Context())
	if err != nil || len(state.Settings.Privacy.Words) != 1 || state.Settings.Privacy.Words[0] != "VALID_SECRET" {
		t.Fatalf("corrected privacy word was not saved: %v (%v)", state.Settings.Privacy.Words, err)
	}
}
