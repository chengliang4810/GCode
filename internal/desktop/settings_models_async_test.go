package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestModelSettingsAutomaticSaveRetainsNewerKeyAndFailedDraft(t *testing.T) {
	app, core := settingsTestApp(t)
	provider := model.Provider{ID: "auto-key", Name: "Auto key", Protocol: model.Chat}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	app.jobs = make(chan appJob, 128)
	t.Cleanup(func() { app.jobs = nil })
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { app.customProviderSettings() })
	}, 1000, 800)
	if err := tt.Click("API key"); err != nil {
		t.Fatal(err)
	}
	tt.Type("first")
	if err := tt.Click("Provider name"); err != nil {
		t.Fatal(err)
	}
	first := <-app.jobs
	if err := tt.Click("API key"); err != nil {
		t.Fatal(err)
	}
	tt.Type("-second")
	if err := tt.Click("Provider name"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-app.jobs:
		t.Fatal("a second save started before the first completed")
	default:
	}
	err := first.Operation.Apply(context.Background(), core)
	if err != nil {
		t.Fatal(err)
	}
	app.commandFinished(first.Operation, nil)
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	app.apply(snapshot)
	tt.Frame()
	next := <-app.jobs
	if next.Operation.(contracts.SaveProvider).Provider.Provider.APIKey != "first-second" {
		t.Fatal("automatic save discarded the newer key")
	}
	app.commandFinished(next.Operation, errors.New("credential write failed"))
	tt.Frame()
	tt.Advance(time.Second)
	if app.runtimeUI.key != "first-second" || !app.modelsUI.inlineDirty || !tt.HasText("credential write failed") {
		t.Fatal("failed automatic save lost the draft or error")
	}
	select {
	case <-app.jobs:
		t.Fatal("failed save retried without a new edit")
	default:
	}
}

func TestModelSettingsQueuedSaveKeepsNewerInputAndWaitsBeforeNavigation(t *testing.T) {
	app, core := settingsTestApp(t)
	app.route, app.section = "settings", "Model settings"
	// Exercise the native command queue without attaching a graphics window.
	app.jobs = make(chan appJob, 128)
	t.Cleanup(func() { app.jobs = nil })
	app.addCustomProvider()
	id := app.modelsUI.selected
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16)).Children(func() {
			ui.Show(func() bool { return app.settingsSectionSignal().Get() == "Model settings" }, app.customProviderSettings)
		})
	}, 1000, 800)
	if id == "" || app.modelsUI.selected != id || !app.modelsUI.inlineSaving {
		t.Fatal("pending provider creation lost its selected draft")
	}
	complete := func(command contracts.Operation) {
		t.Helper()
		err := command.Apply(context.Background(), core)
		app.commandFinished(command, err)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, snapshotErr := core.Snapshot(context.Background())
		if snapshotErr != nil {
			t.Fatal(snapshotErr)
		}
		app.apply(snapshot)
		tt.Frame()
	}
	complete((<-app.jobs).Operation)
	if app.modelsUI.selected != id || !tt.HasText("Base URL") {
		t.Fatal("completed empty provider creation did not display its editor")
	}
	app.runtimeUI.provider.BaseURL = "https://first.example.com/v1"
	app.runtimeUI.key = "first-test-key"
	app.markInlineProviderDirty()
	app.saveInlineProvider()
	firstSave := <-app.jobs

	// Typing can continue while disk/network work is outstanding.
	app.runtimeUI.provider.BaseURL = "https://second.example.com/v1"
	app.runtimeUI.key = "second-test-key"
	app.markInlineProviderDirty()
	app.selectSettingsSection("Skills")
	complete(firstSave.Operation)
	if app.section != "Model settings" || !app.modelsUI.inlineDirty ||
		app.runtimeUI.key != "second-test-key" || app.runtimeUI.provider.BaseURL != "https://second.example.com/v1" {
		t.Fatal("an older save discarded newer input or navigated before saving it")
	}
	app.saveInlineProvider()
	complete((<-app.jobs).Operation)
	if app.section != "Skills" || app.runtimeUI.key != "" {
		t.Fatal("navigation did not resume after the current draft was saved")
	}
	snapshot, _ := core.Snapshot(context.Background())
	if len(snapshot.CustomProviders) != 1 || snapshot.CustomProviders[0].Provider.BaseURL != "https://second.example.com/v1" ||
		!snapshot.CustomProviders[0].HasAPIKey {
		t.Fatal("the newest queued draft did not reach the real core")
	}
	app.selectSettingsSection("Model settings")
	tt.Frame()
	app.runtimeUI.key = "key-before-leaving-settings"
	app.markInlineProviderDirty()
	app.OpenRoute("chat")
	if app.route != "settings" {
		t.Fatal("left settings before the key was saved")
	}
	complete((<-app.jobs).Operation)
	if app.route != "chat" {
		t.Fatal("did not leave settings after saving")
	}
	key, err := core.RevealProviderKey(context.Background(), id)
	if err != nil || key != "key-before-leaving-settings" {
		t.Fatal("leaving settings lost the focused key draft")
	}
}
