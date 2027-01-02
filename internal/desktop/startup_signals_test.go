package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNewConversationBindings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	app, err := New(desktopCore(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.state.Settings.General.Language = "en"
	tt := ui.NewTester(app.View, 900, 600)
	t.Cleanup(tt.Close)
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/go")
	if !app.prompt.open || len(app.prompt.choices) == 0 || app.prompt.choices[0].ref.ID != "goal" {
		t.Fatalf("prompt suggestions missing: %+v", app.prompt.choices)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.prompt.open || app.draft != "/go" {
		t.Fatalf("dismissal lost draft: %q, open=%v", app.draft, app.prompt.open)
	}
	base := app.theme.FontSize
	tt.SetPreferences(ui.Preferences{TextScale: 1.5, ReduceMotion: true})
	tt.Frame()
	if app.theme.FontSize != base*1.5 || !app.shellReduced || app.draft != "/go" {
		t.Fatalf("updated font=%g, reduced=%v, draft=%q", app.theme.FontSize, app.shellReduced, app.draft)
	}
	if !tt.Focused("Message") {
		t.Fatal("zooming lost the active editor")
	}
	if reads := tt.Untracked(); len(reads) != 0 {
		t.Errorf("untracked reads: %v", reads)
	}
	if writes := tt.OwnedWrites(); len(writes) != 0 {
		t.Errorf("writes during view construction: %v", writes)
	}
}
