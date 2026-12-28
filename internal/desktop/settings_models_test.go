package desktop

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestModelMetadataDialogIsIsolatedAndPersistsToRealCore(t *testing.T) {
	app, core := settingsTestApp(t)
	provider := model.Provider{ID: "modal", Name: "Models", Protocol: model.Chat, BaseURL: "https://example.com/v1",
		Models: []model.Model{{ID: "first"}, {ID: "second"}}}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() { app.customProviderSettings() })
		app.settingsRemovalDialog()
	}, 1000, 800)
	if err := tt.Click("Edit model first"); err != nil {
		t.Fatal(err)
	}
	if !app.modelsUI.metadataVisibility().Peek() {
		t.Fatal("model metadata did not open as a separate dialog")
	}
	app.modelsUI.draft.model.ID = "edited-first"
	app.modelsUI.draft.context = "64000"
	app.modelsUI.draft.model.ReasoningLevels = []string{"low", "high"}
	tt.Frame()
	before, _ := core.Snapshot(context.Background())
	if before.CustomProviders[0].Provider.Models[0].ID != "first" {
		t.Fatal("dialog draft leaked into the core")
	}
	tt.Key(0, ui.KeyEscape)
	if app.modelsUI.metadataVisibility().Peek() {
		t.Fatal("Escape did not close model metadata")
	}
	if err := tt.Click("Edit model first"); err != nil {
		t.Fatal(err)
	}
	if app.modelsUI.draft.model.ID != "first" {
		t.Fatal("canceled model changes were retained as saved values")
	}
	app.modelsUI.draft.model.ID = "edited-first"
	app.modelsUI.draft.context = "64000"
	app.modelsUI.draft.model.ReasoningLevels = []string{"low", "high"}
	tt.Frame()
	if err := tt.Click("Save model"); err != nil {
		t.Fatal(err)
	}
	after, _ := core.Snapshot(context.Background())
	got := after.CustomProviders[0].Provider.Models
	if app.modelsUI.metadataVisibility().Peek() || got[0].ID != "edited-first" || got[0].ContextWindow != 64000 ||
		!slices.Equal(got[0].ReasoningLevels, []string{"low", "high"}) || got[1].ID != "second" {
		t.Fatalf("dialog did not save only the selected model: %+v, %s", got, app.errorText)
	}
	if err := tt.Click("Add model"); err != nil {
		t.Fatal(err)
	}
	app.modelsUI.draft.model.ID = "third"
	tt.Frame()
	if err := tt.Click("Save model"); err != nil {
		t.Fatal(err)
	}
	after, _ = core.Snapshot(context.Background())
	if len(after.CustomProviders[0].Provider.Models) != 3 {
		t.Fatal("add-model dialog did not persist a new model")
	}
	if err := tt.Click("Provider actions"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Remove provider"); err != nil {
		t.Fatal(err)
	}
	before, _ = core.Snapshot(context.Background())
	if len(before.CustomProviders) != 1 || !app.settingsRemoval.visibility().Peek() {
		t.Fatal("provider was removed before confirmation")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Provider actions"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Remove provider"); err != nil {
		t.Fatal(err)
	}
	holdDelete(t, tt, "Confirm delete")
	after, _ = core.Snapshot(context.Background())
	if len(after.CustomProviders) != 0 {
		t.Fatal("confirmed removal did not reach core")
	}
}

func TestModelSettingsDeleteAndProviderToggleUseRealCore(t *testing.T) {
	app, core := settingsTestApp(t)
	provider := model.Provider{
		ID: "custom", Name: "My provider", BaseURL: "https://example.com/v1", Protocol: model.Chat, APIKey: "private-value",
		Models: []model.Model{{ID: "first"}, {ID: "second"}},
	}
	if err := core.SaveProvider(context.Background(), contracts.SaveProvider{
		Provider: &contracts.ProviderInput{Provider: provider},
	}); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(context.Background())
	app.apply(state)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(16)).Children(func() { app.customProviderSettings() })
	}, 1000, 1100)
	for _, label := range []string{"Enable model first", "Move model 1 up", "Move model 1 down", "Model actions first"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("model row retained obsolete control %q", label)
		}
	}
	if err := tt.Click("Remove model first"); err != nil {
		t.Fatal(err)
	}
	state, _ = core.Snapshot(context.Background())
	if len(state.Models) != 1 || state.Models[0].ID != "custom/second" ||
		len(state.CustomProviders[0].Provider.Models) != 1 ||
		state.CustomProviders[0].Provider.Models[0].ID != "second" || !state.CustomProviders[0].HasAPIKey {
		t.Fatal("model deletion did not update execution catalog while retaining the other model and credentials")
	}
	if err := tt.Click("Enable provider My provider"); err != nil {
		t.Fatal(err)
	}
	state, _ = core.Snapshot(context.Background())
	if len(state.Models) != 0 || !state.CustomProviders[0].Provider.Disabled {
		t.Fatal("disabled provider still supplied selectable models")
	}
}

func TestModelSettingsSaveFailureRetainsDraft(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.addCustomProvider()
	app.runtimeUI.provider.Name = "Draft"
	app.runtimeUI.provider.BaseURL = "https://example.com/v1"
	app.runtimeUI.key = "draft-secret"
	app.runtimeUI.provider.Models = []model.Model{{ID: "draft-model"}}
	app.markInlineProviderDirty()
	// The native asynchronous completion path restores the same draft; an
	// obsolete failure must not replace a newly selected provider.
	command := contracts.SaveProvider{ID: "inline-failure", Provider: &contracts.ProviderInput{Provider: app.runtimeUI.provider}}
	command.Provider.Provider.APIKey = app.runtimeUI.key
	app.modelsUI.selected = command.Provider.Provider.ID
	app.modelsUI.inlineSaving, app.modelsUI.inlinePending = true, command.Provider
	app.modelsUI.inlinePendingKey = command.ID
	app.commandFinished(command, os.ErrPermission)
	if app.modelsUI.inlineSaving || app.modelsUI.inlineError == "" || app.runtimeUI.key != "draft-secret" || app.runtimeUI.provider.Models[0].ID != "draft-model" {
		t.Fatal("failed save lost the editable provider draft")
	}
	app.runtimeUI.provider.ID = "newer-provider"
	app.modelsUI.inlineID, app.modelsUI.selected = "newer-provider", "newer-provider"
	app.runtimeUI.key = "newer-secret"
	app.modelsUI.inlineError = ""
	app.commandFinished(command, os.ErrPermission)
	if app.modelsUI.inlineError != "" || app.runtimeUI.key != "newer-secret" {
		t.Fatal("stale provider failure overwrote a newer draft")
	}
}

func TestModelSettingsRevealKeepsUnsubmittedDraft(t *testing.T) {
	for _, test := range []struct {
		name, action string
	}{
		{name: "reveal", action: "Show API key"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, core := settingsTestApp(t)
			provider := model.Provider{ID: "draft-actions", Name: "Draft actions", Protocol: model.Chat, BaseURL: "https://example.com/v1",
				Models: []model.Model{{ID: "model"}}}
			app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16)).Children(func() { app.customProviderSettings() })
			}, 1000, 800)
			if err := tt.Click("API key"); err != nil {
				t.Fatal(err)
			}
			tt.Type("unsubmitted-secret")
			if err := tt.Click(test.action); err != nil {
				t.Fatal(err)
			}
			snapshot, _ := core.Snapshot(context.Background())
			if snapshot.CustomProviders[0].HasAPIKey {
				t.Fatal("a local draft action unexpectedly submitted the secret")
			}
			if test.name == "reveal" && (app.runtimeUI.key != "unsubmitted-secret" || !app.modelsUI.showKey) {
				t.Fatal("revealing the secret lost the current draft")
			}
		})
	}
}

func TestModelSettingsKeySavesOnlyOnBlur(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{700, 1000} {
			t.Run(fmt.Sprintf("dark=%t/width=%d", dark, width), func(t *testing.T) {
				app, core := settingsTestApp(t)
				app.palette = design.Palette("gcode-dark", dark)
				provider := model.Provider{ID: "auto-key", Name: "Auto key", Protocol: model.Chat}
				app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(app.palette.UI())
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { app.customProviderSettings() })
				}, float32(width), 800)
				if err := tt.Click("API key"); err != nil {
					t.Fatal(err)
				}
				tt.Type("first-")
				tt.Advance(400 * time.Millisecond)
				tt.Type("secret")
				tt.Advance(400 * time.Millisecond)
				key, err := core.RevealProviderKey(context.Background(), provider.ID)
				if err != nil || key != "" {
					t.Fatal("saved while the input was focused")
				}
				if _, ok := tt.Find("Save provider"); ok {
					t.Fatal("manual provider save is still present")
				}
				tt.Key(0, ui.KeyEnter)
				if !app.modelsUI.inlineDirty {
					t.Fatal("Enter saved a focused input")
				}
				if err := tt.Click("Provider name"); err != nil {
					t.Fatal(err)
				}
				key, err = core.RevealProviderKey(context.Background(), provider.ID)
				if err != nil || key != "first-secret" {
					t.Fatalf("automatic save failed: %v", err)
				}
				if app.modelsUI.inlineDirty || app.runtimeUI.key != "" {
					t.Fatal("successful save retained the secret draft")
				}
			})
		}
	}
}

func TestModelSettingsRevealSavedKey(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{700, 1000} {
			t.Run(fmt.Sprintf("dark=%v/width=%v", dark, width), func(t *testing.T) {
				app, core := settingsTestApp(t)
				app.palette = design.Palette("gcode", dark)
				provider := model.Provider{ID: "saved-key", Name: "Saved key", Protocol: model.Chat,
					BaseURL: "https://example.com/v1", APIKey: "saved-original-secret"}
				app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(app.palette.UI())
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16)).Children(func() { app.customProviderSettings() })
				}, float32(width), 800)
				if err := tt.Click("Show API key"); err != nil {
					t.Fatal(err)
				}
				if field, ok := tt.AccessNamed("API key"); !ok || field.Password || field.Value != provider.APIKey {
					t.Fatal("eye button did not display the saved API key")
				}
				if app.modelsUI.inlineDirty || app.runtimeUI.key != "" {
					t.Fatal("revealing a saved key changed the edit draft")
				}
				if err := tt.Click("Hide API key"); err != nil {
					t.Fatal(err)
				}
				if field, ok := tt.AccessNamed("API key"); !ok || !field.Password || field.Value == provider.APIKey {
					t.Fatal("hiding the API key left it visible")
				}
				if app.modelsUI.revealedKey != "" {
					t.Fatal("hidden key retained its reveal buffer")
				}
				if err := tt.Click("Show API key"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("API key"); err != nil {
					t.Fatal(err)
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("replacement-secret")
				if app.runtimeUI.key != "replacement-secret" {
					t.Fatal("editing a revealed key did not update the draft")
				}
				if err := tt.Click("Provider name"); err != nil {
					t.Fatal(err)
				}
				saved, err := core.RevealProviderKey(context.Background(), provider.ID)
				if err != nil || saved != "replacement-secret" {
					t.Fatal("edited key did not reach the core")
				}
				if err := tt.Click("Show API key"); err != nil {
					t.Fatal(err)
				}
				if field, ok := tt.AccessNamed("API key"); !ok || field.Password || field.Value != "replacement-secret" {
					t.Fatal("eye button displayed an obsolete key after save")
				}
				app.selectSettingsSection("General")
				if app.modelsUI.revealedKey != "" || app.modelsUI.showKey {
					t.Fatal("leaving model settings retained the revealed key")
				}
				snapshot, err := core.Snapshot(context.Background())
				if err != nil || snapshot.CustomProviders[0].Provider.APIKey != "" || !snapshot.CustomProviders[0].HasAPIKey {
					t.Fatal("revealing the key changed public snapshot redaction")
				}
			})
		}
	}
}

func TestModelSettingsRevealedKeyIsNotResubmittedByUnrelatedEdits(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{700, 1000} {
			t.Run(fmt.Sprintf("dark=%v/width=%d", dark, width), func(t *testing.T) {
				checkProviderKeyConflict(t, dark, width)
			})
		}
	}
}

func checkProviderKeyConflict(t *testing.T, dark bool, width int) {
	t.Helper()
	app, core := settingsTestApp(t)
	app.palette = design.Palette("gcode", dark)
	provider := model.Provider{ID: "saved", Name: "Saved", Protocol: model.Chat,
		BaseURL: "https://example.com/v1", APIKey: "original-secret"}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Background(app.palette.Background)).Children(func() { app.customProviderSettings() })
	}, float32(width), 800)
	if err := tt.Click("Show API key"); err != nil {
		t.Fatal(err)
	}
	// Another client rotates the key while this UI still displays its old value.
	provider.APIKey = "rotated-secret"
	if err := core.SaveProvider(context.Background(), contracts.SaveProvider{Version: app.modelsUI.inlineVersion, Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Provider name"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Renamed")
	if err := tt.Click("Provider Base URL"); err != nil {
		t.Fatal(err)
	}
	key, err := core.RevealProviderKey(context.Background(), provider.ID)
	if err != nil || key != "rotated-secret" {
		t.Fatal("unrelated edit overwrote the saved key with an old revealed value")
	}
	tt.Frame()
	if !app.modelsUI.inlineConflict || !app.modelsUI.inlineDirty || app.runtimeUI.provider.Name != "Renamed" {
		t.Fatal("stale edit was overwritten or lost instead of being offered for review")
	}
	if field, ok := tt.AccessNamed("API key"); !ok || !field.Password || app.modelsUI.revealedKey != "" {
		t.Fatal("stale key remained visible after a conflict")
	}
	captureWorkbenchAudit(t, tt, fmt.Sprintf("provider-conflict-%d-dark-%t", width, dark))
	if err := tt.Click("Discard and reload"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.modelsUI.inlineConflict || app.modelsUI.inlineDirty || app.modelsUI.revealedKey != "" ||
		app.runtimeUI.provider.Name != "Saved" || app.modelsUI.inlineBase.KeyRevision != 1 {
		t.Fatal("reloading did not restore the newer provider and clear the revealed key")
	}
}

func TestModelSettingsDiscardsObsoleteKeyReveal(t *testing.T) {
	for _, action := range []string{"edit", "leave", "switch"} {
		t.Run(action, func(t *testing.T) {
			app, core := settingsTestApp(t)
			provider := model.Provider{ID: "saved", Name: "Saved", Protocol: model.Chat,
				BaseURL: "https://example.com/v1", APIKey: "original-secret"}
			app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
			app.modelsUI.selected = provider.ID
			app.syncInlineProvider(app.state.CustomProviders[0])
			id, finish := app.modelsUI.beginKeyReveal()
			key, err := core.RevealProviderKey(t.Context(), id)
			if err != nil || key != "original-secret" || !app.modelsUI.keyLoading {
				t.Fatal("saved key was unavailable to the editor")
			}
			switch action {
			case "edit":
				app.runtimeUI.key = "new-draft"
				app.markInlineProviderDirty()
			case "leave":
				app.selectSettingsSection("General")
			case "switch":
				app.modelsUI.selected = "other"
				app.syncInlineProvider(contracts.ProviderConfiguration{Provider: model.Provider{ID: "other"}})
			}
			finish(key, err)
			if app.modelsUI.showKey || app.modelsUI.revealedKey != "" || app.modelsUI.keyLoading {
				t.Fatal("obsolete reveal populated the current editor")
			}
			if action == "edit" && app.runtimeUI.key != "new-draft" {
				t.Fatal("obsolete reveal overwrote a newer key draft")
			}
		})
	}
}

func TestSettingsProviderReselectPreservesBlurSave(t *testing.T) {
	app, core := settingsTestApp(t)
	provider := model.Provider{ID: "blur", Name: "Initial", Protocol: model.Chat, BaseURL: "https://example.test/v1"}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	app.OpenRoute("settings/Model settings")
	tt := ui.NewTester(app.View, 1320, 880)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	edit := func(label, value string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
		click("Search settings")
	}
	checkFetch := func(enabled bool) {
		t.Helper()
		if button, ok := tt.AccessByRole(ui.RoleButton, "Fetch models"); !ok || button.Disabled == enabled {
			t.Fatalf("fetch available = %t, want %t, editor %q", ok && !button.Disabled, enabled, app.modelsUI.inlineID)
		}
	}
	state := &app.modelsUI
	for _, name := range []string{"direct", "reselected"} {
		if name == "reselected" {
			click("Model settings")
			click("Model settings")
		}
		checkFetch(true)
		edit("Provider name", name)
		url := "https://" + name + ".test/v1"
		edit("Provider Base URL", url)
		saved := desktopSnapshot(t, core).CustomProviders[0].Provider
		if saved.Name != name || saved.BaseURL != url || state.inlineID != provider.ID || state.inlineDirty {
			t.Fatalf("blur lost its provider: %+v, editor %q", saved, state.inlineID)
		}
	}
	edit("Provider Base URL", "malformed")
	click("Model settings")
	if state.inlineError == "" || !state.inlineDirty || app.runtimeUI.provider.BaseURL != "malformed" {
		t.Fatal("reselection discarded a validation failure")
	}
	checkFetch(false)
	holdDesktopJobs(t, app)
	edit("Provider Base URL", provider.BaseURL)
	pending := state.inlinePendingKey
	click("Model settings")
	if pending == "" || state.inlinePendingKey != pending || !state.inlineSaving || len(app.jobs) != 1 {
		t.Fatal("reselection detached or repeated a pending save")
	}
	checkFetch(false)
	edit("Provider name", "queued")
	click("Model settings")
	for range 2 {
		if len(app.jobs) != 1 {
			t.Fatal("lost the queued blur")
		}
		job := <-app.jobs
		snapshot, err, readErr := app.runJob(job)
		if err != nil || readErr != nil {
			t.Fatalf("save: %v / %v", err, readErr)
		}
		app.finishDispatchedCommand(job, nil)
		app.apply(snapshot)
		tt.Frame()
	}
	checkFetch(true)
	saved := desktopSnapshot(t, core).CustomProviders[0].Provider
	if saved.Name != "queued" || saved.BaseURL != provider.BaseURL || state.inlineDirty || state.inlineSaving || len(app.jobs) != 0 {
		t.Fatalf("in-flight blur did not settle: %+v", saved)
	}
	click("Fetch models")
	if len(app.jobs) != 1 || !state.fetchVisibility().Peek() {
		t.Fatal("reselected provider cannot fetch models")
	}
	if fetch, ok := (<-app.jobs).Operation.(contracts.FetchProviderModels); !ok || fetch.ID != provider.ID {
		t.Fatal("fetch lost the provider binding")
	}
}

func TestModelSettingsInlineBlurReachesRealCore(t *testing.T) {
	app, core := settingsTestApp(t)
	provider := model.Provider{ID: "inline-input", Name: "Inline inputs", Protocol: model.Chat, BaseURL: "https://example.com/v1",
		Models: []model.Model{{ID: "model"}}}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16)).Children(func() { app.customProviderSettings() })
	}, 1000, 800)
	if err := tt.Click("API key"); err != nil {
		t.Fatal(err)
	}
	tt.Type("saved-secret")
	if err := tt.Click("Provider name"); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(context.Background())
	if !snapshot.CustomProviders[0].HasAPIKey || app.runtimeUI.key != "" || app.modelsUI.inlineDirty {
		t.Fatal("leaving the key input did not save it and clear the local secret")
	}
	for _, test := range []struct {
		name, url string
	}{
		{name: "blur", url: "https://other.example.com/v1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := tt.Click("Provider Base URL"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type(test.url)
			if err := tt.Click("Provider name"); err != nil {
				t.Fatal(err)
			}
			snapshot, _ := core.Snapshot(context.Background())
			saved := snapshot.CustomProviders[0]
			if saved.Provider.BaseURL != test.url || !saved.HasAPIKey || app.modelsUI.inlineDirty {
				t.Fatalf("editing URL did not save while retaining the stored key: %+v", saved)
			}
		})
	}
}
