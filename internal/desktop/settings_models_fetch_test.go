package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/modelcatalog"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestProviderModelFetchDialogAddsSelectedModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("model list used wrong endpoint: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"fresh-one"},{"id":"fresh-two"},{"id":"existing"}]}`)
	}))
	t.Cleanup(server.Close)

	app, core := settingsTestApp(t)
	provider := model.Provider{ID: "fetcher", Name: "List models", Protocol: model.Chat, BaseURL: server.URL + "/v1", APIKey: "fetch-key", Models: []model.Model{{ID: "existing"}}}
	if err := core.SaveProvider(context.Background(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	app.apply(snapshot)
	app.route, app.section = "settings", "Model settings"
	// Exercise the native command queue without attaching a graphics window.
	app.jobs = make(chan appJob, 128)
	t.Cleanup(func() { app.jobs = nil })

	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16)).Children(func() { app.customProviderSettings() })
	}, 1000, 800)
	tt.Frame()
	if app.modelsUI.selected != "fetcher" || app.modelsUI.inlineID != "fetcher" {
		t.Fatalf("configured provider was not selected: %q / %q", app.modelsUI.selected, app.modelsUI.inlineID)
	}

	// The dialog and progress must exist before the queued request is executed.
	if err := tt.Click("Fetch models"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !app.modelsUI.fetchVisibility().Peek() || !tt.HasText("Fetching models…") {
		t.Fatal("fetch dialog must open before executing the request")
	}
	command := <-app.jobs
	if command, ok := command.Operation.(contracts.FetchProviderModels); !ok || command.ID != "fetcher" {
		t.Fatalf("unexpected fetch command: %+v", command)
	}
	if err := command.Apply(context.Background(), core); err != nil {
		t.Fatal(err)
	}
	app.commandFinished(command.Operation, nil)
	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshot, _ = core.Snapshot(context.Background())
		if snapshot.CustomProviders[0].ModelFetch != nil && snapshot.CustomProviders[0].ModelFetch.State != "fetching" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("model fetch never finished")
		}
		time.Sleep(5 * time.Millisecond)
	}
	app.jobs = nil // Synchronous catalog lookup in the component harness.
	app.apply(snapshot)
	app.jobs = make(chan appJob, 128)
	if !app.modelsUI.fetchVisibility().Peek() {
		t.Fatal("a ready fetch did not open the selection dialog")
	}
	tt.Frame()
	if !tt.HasText("Fetched models") || !tt.HasText("fresh-one") || !tt.HasText("existing") {
		t.Fatalf("dialog did not list fetched models: %v", tt.Texts())
	}
	if err := tt.Click("fresh-two"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("2 selected") {
		t.Fatalf("selection count did not follow the unchecked row: %v", tt.Texts())
	}
	if err := tt.Click("Save models"); err != nil {
		t.Fatal(err)
	}
	if !app.modelsUI.fetchVisibility().Peek() || app.modelsUI.fetchPendingID == "" || app.selectedFetchedModelCount() != 2 {
		t.Fatal("dispatch discarded the draft before the host acknowledged the save")
	}
	save := <-app.jobs
	if _, ok := save.Operation.(contracts.SaveProvider); !ok {
		t.Fatalf("confirmation did not save the provider: %+v", save)
	}
	if err := save.Apply(context.Background(), core); err != nil {
		t.Fatal(err)
	}
	snapshot, _ = core.Snapshot(context.Background())
	app.apply(snapshot)
	tt.Frame()
	if !app.modelsUI.fetchVisibility().Peek() || app.selectedFetchedModelCount() != 2 {
		t.Fatal("an early subscription update discarded the draft")
	}
	app.finishDispatchedCommand(save, nil)
	tt.Frame()
	saved := snapshot.CustomProviders[0].Provider
	if len(saved.Models) != 2 || saved.Models[0].ID != "existing" || saved.Models[1].ID != "fresh-one" {
		t.Fatalf("confirmation did not add only the selected models: %+v", saved.Models)
	}
	if !snapshot.CustomProviders[0].HasAPIKey {
		t.Fatal("adding fetched models dropped the saved provider key")
	}
	if app.modelsUI.fetchVisibility().Peek() {
		t.Fatal("a consumed fetch result reopened its dialog")
	}
}

func TestProviderModelFetchSaveRejectionKeepsEditableSelection(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(fmt.Sprintf("conflict=%v", conflict), func(t *testing.T) {
			app, core := settingsTestApp(t)
			provider := model.Provider{ID: "batch", Name: "Batch", Protocol: model.Chat, BaseURL: "https://example.test/v1",
				Models: []model.Model{{ID: "one", ContextWindow: 4000}, {ID: "two", ContextWindow: 8000}}}
			app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
			app.route, app.section = "settings", "Model settings"
			state := &app.modelsUI
			app.syncInlineProvider(app.state.CustomProviders[0])
			app.state.CustomProviders[0].ModelFetch = &contracts.ModelFetch{ProviderID: provider.ID, State: "ready", Models: []string{"one", "two"}, StartedAt: time.Now()}
			state.fetchVersion, state.fetchLoading = state.inlineVersion, true
			state.fetchVisibility().Set(true)
			app.syncModelFetchDialog()
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(app.palette.UI())
				app.customProviderSettings()
			}, 900, 600)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			click("two")
			click("Image input for one")
			edit := func(text string) {
				click("Context window for one")
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type(text)
			}
			check := func(context string) {
				t.Helper()
				tt.Frame()
				validation := state.fetchValidation.Peek()
				if !state.fetchVisibility().Peek() || len(state.fetchRows) != 2 || !state.fetchRows[0].Checked || state.fetchRows[1].Checked ||
					state.fetchRows[0].Draft.context != context || !slices.Contains(state.fetchRows[0].Draft.model.InputTypes, "image") ||
					validation == "" || state.fetchPendingID != "" || state.inlineDirty || state.inlineConflict {
					t.Fatalf("rejected save lost draft or poisoned provider: rows=%+v validation=%q pending=%q", state.fetchRows, validation, state.fetchPendingID)
				}
				if _, ok := tt.AccessByRole(ui.RoleAlert, validation); !ok {
					t.Fatalf("missing feedback %q", validation)
				}
			}
			edit("-1")
			click("Save models")
			check("-1")
			edit("65536")
			app.jobs = make(chan appJob, 1)
			t.Cleanup(func() { app.jobs = nil })
			app.dispatch(contracts.RefreshResources{Action: contracts.ListFileAgents})
			click("Save models")
			check("65536")
			if _, ok := (<-app.jobs).Operation.(contracts.RefreshResources); !ok {
				t.Fatal("full queue replaced the existing job")
			}
			click("Save models")
			if len(app.jobs) != 1 || state.fetchPendingID == "" {
				t.Fatal("valid retry was not queued")
			}
			job := <-app.jobs
			assertSavingDialog(t, tt, state.fetchVisibility())
			for _, label := range []string{"Select all models", "one", "Context window for one", "Image input for one", "Save models"} {
				if control, ok := tt.AccessNamed(label); !ok || !control.Disabled {
					t.Fatalf("pending import control %q: %+v", label, control)
				}
			}
			if conflict {
				provider.Name = "Changed elsewhere"
				desktopExecute(t, core, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}, Version: state.fetchVersion})
			}
			snapshot, err, readErr := app.runJob(job)
			if readErr != nil || (conflict && !errors.Is(err, contracts.ErrProviderConfigurationChanged)) || (!conflict && err != nil) {
				t.Fatalf("save = %v, read = %v", err, readErr)
			}
			app.finishDispatchedCommand(job, err)
			app.apply(snapshot)
			tt.Frame()
			saved := desktopSnapshot(t, core).CustomProviders[0].Provider
			if conflict {
				check("65536")
				app.finishDispatchedCommand(job, nil)
				check("65536")
				if saved.Name != provider.Name || saved.Models[0].ContextWindow != 4000 {
					t.Fatalf("overwrote another editor: %+v", saved)
				}
				captureFrostEvidence(t, tt, "batch-model-conflict")
				click("Save models")
				check("65536")
				if len(app.jobs) != 0 {
					t.Fatal("retry silently rebased on a changed provider")
				}
				return
			}
			if state.fetchVisibility().Peek() || len(state.fetchRows) != 0 || saved.Models[0].ContextWindow != 65536 ||
				!slices.Contains(saved.Models[0].InputTypes, "image") || saved.Models[1].ContextWindow != 8000 {
				t.Fatalf("host did not commit the selection: %+v", saved)
			}
		})
	}
}

func TestProviderModelFetchMetadataSelectionAndManualOverrides(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{
			"alpha":{"api":"https://alpha.example/v1","models":{"known":{"id":"known","limit":{"context":32000,"output":4000}}}},
			"beta":{"api":"https://example.com/v1","models":{"known":{"id":"known","limit":{"context":65536,"output":8192},"modalities":{"input":["text","image"]},"reasoning_options":[{"type":"effort","values":["minimal","low","high"]}]}}}
		}`)
	}))
	t.Cleanup(server.Close)
	catalog, err := modelcatalog.Open(modelcatalog.Options{Directory: t.TempDir(), URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	app, core := settingsAppForCore(t, desktopCoreWithCatalog(t, catalog))
	provider := model.Provider{ID: "fetcher", Name: "List models", Protocol: model.Messages, BaseURL: "https://example.com/v1",
		Models: []model.Model{{ID: "existing", ContextWindow: 10000}}}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	app.route, app.section = "settings", "Model settings"
	app.modelsUI.inlineID, app.modelsUI.selected = provider.ID, provider.ID
	app.state.CustomProviders[0].ModelFetch = &contracts.ModelFetch{ProviderID: provider.ID, State: "ready",
		Models: []string{"known", "unknown", "existing"}, StartedAt: time.Now()}
	app.modelsUI.fetchVersion = contracts.ProviderConfigurationVersion(app.state.CustomProviders[0].Provider, false)
	app.modelsUI.fetchVisibility().Set(true)
	app.modelsUI.fetchLoading = true
	app.syncModelFetchDialog()
	rows := app.modelsUI.fetchRows
	if rows[0].Draft.context != "65536" || rows[0].Draft.output != "8192" ||
		!slices.Equal(rows[0].Draft.model.InputTypes, []string{"text", "image"}) ||
		!slices.Equal(rows[0].Draft.model.ReasoningLevels, []string{"low", "high"}) ||
		rows[1].Draft.context != "200000" || !rows[2].Configured {
		t.Fatalf("metadata/defaults/configured models are incorrect: %+v", rows)
	}
	for _, row := range rows {
		if !row.Checked {
			t.Fatalf("row %q was not selected by default", row.ID)
		}
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.modelFetchDialog()
	}, 1000, 800)
	if err := tt.Click("Select all models"); err != nil {
		t.Fatal(err)
	}
	if app.selectedFetchedModelCount() != 0 {
		t.Fatal("master checkbox did not deselect all importable models")
	}
	if err := tt.Click("Select all models"); err != nil {
		t.Fatal(err)
	}
	if app.selectedFetchedModelCount() != 3 {
		t.Fatal("master checkbox did not select existing and new models")
	}
	if err := tt.Click("Select all models"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("known"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Already configured") || tt.HasText("Invert selection") || tt.HasText("No model details found. Review the defaults before importing.") {
		t.Fatal("obsolete model annotations remain")
	}
	if err := tt.Click("Image input for known"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("existing"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Image input for existing"); err != nil {
		t.Fatal(err)
	}
	app.modelsUI.fetchRows[2].Draft.context = "33333"
	// Invalid values must leave the editable list open for correction.
	app.modelsUI.fetchRows[0].Draft.context = "-1"
	app.confirmFetchModels()
	tt.Frame()
	if !app.modelsUI.fetchVisibility().Peek() || !tt.HasText("Context") {
		t.Fatal("invalid token count hid the editable list")
	}
	app.modelsUI.fetchRows[0].Draft.context = "123456"
	app.confirmFetchModels()
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	saved := snapshot.CustomProviders[0].Provider.Models
	if len(saved) != 2 || saved[0].ID != "existing" || saved[0].ContextWindow != 33333 || !slices.Contains(saved[0].InputTypes, "image") ||
		saved[1].ID != "known" || saved[1].ContextWindow != 123456 || saved[1].MaxOutput != 8192 ||
		slices.Contains(saved[1].InputTypes, "image") || !slices.Equal(saved[1].ReasoningLevels, []string{"low", "high"}) {
		t.Fatalf("selected metadata/manual overrides were not persisted: %+v", saved)
	}
}

func TestProviderModelFetchEditsExistingModelsWithoutReplacingHiddenFields(t *testing.T) {
	app, core := settingsTestApp(t)
	provider := model.Provider{ID: "existing-only", Name: "Models", Protocol: model.Chat, BaseURL: "https://example.test/v1", Models: []model.Model{
		{ID: "editable", ContextWindow: 10000, MaxOutput: 4096, InputPrice: .3, InputTypes: []string{"text", "audio"}, ReasoningLevels: []string{"high"}},
		{ID: "unchecked", ContextWindow: 20000, InputTypes: []string{"text"}},
	}}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	app.route, app.section = "settings", "Model settings"
	app.modelsUI.inlineID = provider.ID
	app.state.CustomProviders[0].ModelFetch = &contracts.ModelFetch{ProviderID: provider.ID, State: "ready",
		Models: []string{"editable", "unchecked"}, StartedAt: time.Now()}
	app.modelsUI.fetchVersion = contracts.ProviderConfigurationVersion(app.state.CustomProviders[0].Provider, false)
	app.modelsUI.fetchVisibility().Set(true)
	app.modelsUI.fetchLoading = true
	app.syncModelFetchDialog()
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.modelFetchDialog()
	}, 900, 600)
	if app.selectedFetchedModelCount() != 2 {
		t.Fatal("existing models were not selected by default")
	}
	if err := tt.Click("unchecked"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Image input for editable"); err != nil {
		t.Fatal(err)
	}
	app.modelsUI.fetchRows[0].Draft.context = "34567"
	app.modelsUI.fetchRows[1].Draft.context = "99999"
	if err := tt.Click("Save models"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	saved := snapshot.CustomProviders[0].Provider.Models
	if len(saved) != 2 || saved[0].ContextWindow != 34567 || saved[0].MaxOutput != 4096 || saved[0].InputPrice != .3 ||
		!slices.Equal(saved[0].InputTypes, []string{"text", "image", "audio"}) ||
		!slices.Equal(saved[0].ReasoningLevels, []string{"high"}) || saved[1].ContextWindow != 20000 {
		t.Fatalf("existing model edits lost hidden values or changed an unchecked model: %+v", saved)
	}
}

func TestProviderModelFetchDismissAndError(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.route, app.section = "settings", "Model settings"
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "fetcher", Name: "List models", Protocol: model.Chat, BaseURL: "https://example.test/v1",
	}}})
	app.syncInlineProvider(app.state.CustomProviders[0])
	app.modelsUI.fetchVisibility().Set(true)
	app.modelsUI.fetchLoading = true
	app.modelSettingsCommandFinished(contracts.FetchProviderModels{ID: "fetcher"}, fmt.Errorf("model request failed"))
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.modelFetchDialog()
	}, 900, 600)
	if !tt.HasText("model request failed") || !tt.HasText("Retry") || app.modelsUI.fetchLoading {
		t.Fatal("fetch error was not recoverable inside the dialog")
	}
	app.jobs = make(chan appJob, 128)
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	command := <-app.jobs
	app.jobs = nil
	if _, ok := command.Operation.(contracts.FetchProviderModels); !ok || !tt.HasText("Fetching models…") {
		t.Fatal("retry did not restart the request inside the dialog")
	}
	tt.Key(0, ui.KeyEscape)
	if app.modelsUI.fetchVisibility().Peek() {
		t.Fatal("Escape did not dismiss the fetch dialog")
	}
	app.state.CustomProviders = []contracts.ProviderConfiguration{{Provider: model.Provider{ID: "fetcher"},
		ModelFetch: &contracts.ModelFetch{ProviderID: "fetcher", State: "ready", Models: []string{"late"}, StartedAt: time.Now()}}}
	app.syncModelFetchDialog()
	if app.modelsUI.fetchVisibility().Peek() || len(app.modelsUI.fetchRows) != 0 {
		t.Fatal("late model list reopened a dismissed dialog")
	}
}

func TestProviderModelFetchEmptyAndCanceledMetadata(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.route, app.section = "settings", "Model settings"
	app.modelsUI.inlineID = "fetcher"
	config := contracts.ProviderConfiguration{Provider: model.Provider{ID: "fetcher", Name: "List models", Protocol: model.Chat, BaseURL: "https://example.test/v1"},
		ModelFetch: &contracts.ModelFetch{ProviderID: "fetcher", State: "ready", Error: "The provider returned no models.", StartedAt: time.Now()}}
	app.state.CustomProviders = []contracts.ProviderConfiguration{config}
	app.modelsUI.fetchVersion = contracts.ProviderConfigurationVersion(app.state.CustomProviders[0].Provider, false)
	app.modelsUI.fetchVisibility().Set(true)
	app.modelsUI.fetchLoading = true
	app.syncModelFetchDialog()
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.modelFetchDialog()
	}, 900, 600)
	if !tt.HasText("The provider returned no models.") || app.modelsUI.fetchError != "" {
		t.Fatal("an empty result was presented as a failed request")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	app.modelsUI.fetchCancel, app.modelsUI.fetchMetadataLoading = cancel, true
	app.dismissModelFetch()
	if ctx.Err() == nil {
		t.Fatal("closing the dialog did not cancel metadata work")
	}
	app.state.CustomProviders[0].ModelFetch.Models = []string{"late"}
	app.syncModelFetchDialog()
	if app.modelsUI.fetchVisibility().Peek() || app.modelsUI.fetchMetadataLoading || len(app.modelsUI.fetchRows) != 0 {
		t.Fatal("a canceled metadata result restored closed dialog state")
	}
}

func TestProviderModelRequestsRequireSavedEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		baseURL                       string
		disabled, withModel, canFetch bool
	}{
		{name: "empty"},
		{name: "missing address", withModel: true},
		{name: "disabled", baseURL: "http://localhost:11434", disabled: true, withModel: true},
		{name: "first import", baseURL: "http://localhost:11434", canFetch: true},
		{name: "existing model", baseURL: "http://localhost:11434", withModel: true, canFetch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, core := settingsTestApp(t)
			provider := model.Provider{ID: "local", Name: "Local", Protocol: model.Chat, BaseURL: tc.baseURL, Disabled: tc.disabled}
			if tc.withModel {
				provider.Models = []model.Model{{ID: "sample"}}
			}
			desktopExecute(t, core, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
			app.apply(desktopSnapshot(t, core))
			app.route, app.section = "settings", "Model settings"
			app.jobs = make(chan appJob, 8)
			t.Cleanup(func() { app.jobs = nil })
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(app.palette.UI())
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(app.customProviderSettings)
			}, 1000, 800)
			check := func(label string, enabled bool) {
				t.Helper()
				if button, ok := tt.AccessByRole(ui.RoleButton, label); !ok || button.Disabled == enabled {
					t.Errorf("%s: found=%v, disabled=%v, want enabled=%v", label, ok, button.Disabled, enabled)
				}
			}
			check("Add model", true)
			check("Fetch models", tc.canFetch)
			if tc.withModel {
				check("Test model sample", tc.canFetch)
			}
			if tc.canFetch && !tc.withModel {
				if err := tt.Click("Fetch models"); err != nil || len(app.jobs) != 1 || !app.modelsUI.fetchVisibility().Peek() {
					t.Fatalf("initial fetch did not start: %v", err)
				}
				return
			}
			if tc.canFetch {
				if err := tt.Click("Provider Base URL"); err != nil {
					t.Fatal(err)
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Key(0, ui.KeyBackspace)
				check("Fetch models", false)
				check("Test model sample", false)
			}
			app.fetchProviderModels(provider.ID)
			if app.modelsUI.fetchVisibility().Peek() || len(app.jobs) != 0 {
				t.Fatal("invalid request opened the dialog or queued a command")
			}
		})
	}
}

func TestProviderModelFetchClosesWhenEndpointChanges(t *testing.T) {
	app, core := settingsTestApp(t)
	provider := model.Provider{ID: "fetcher", Name: "List models", Protocol: model.Chat, BaseURL: "https://example.test/v1"}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	app.route, app.section = "settings", "Model settings"
	app.syncInlineProvider(app.state.CustomProviders[0])
	holdDesktopJobs(t, app)
	app.fetchProviderModels(provider.ID)
	if !app.modelsUI.fetchLoading {
		t.Fatal("initial fetch did not start")
	}
	provider.BaseURL = ""
	desktopExecute(t, core, contracts.SaveProvider{Version: app.modelsUI.inlineVersion, Provider: &contracts.ProviderInput{Provider: provider}})
	app.apply(desktopSnapshot(t, core))
	app.modelSettingsCommandFinished(contracts.FetchProviderModels{ID: provider.ID}, fmt.Errorf("late error"))
	if app.modelsUI.fetchVisibility().Peek() || app.modelsUI.fetchLoading || app.modelsUI.fetchError != "" {
		t.Fatal("stale listing survived the endpoint change")
	}
}

func TestProviderModelFetchKeepsDraftWhenAnotherClientRefreshes(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.route, app.section = "settings", "Model settings"
	config := contracts.ProviderConfiguration{Provider: model.Provider{ID: "p", Models: []model.Model{{ID: "a"}, {ID: "b"}, {ID: "c"}}}}
	app.state.CustomProviders = []contracts.ProviderConfiguration{config}
	state := &app.modelsUI
	state.inlineID = "p"
	state.fetchVersion = contracts.ProviderConfigurationVersion(config.Provider, false)
	state.fetchVisibility().Set(true)
	state.fetchLoading = true
	first := time.Now()
	for i, ids := range [][]string{{"a", "b", "c"}, {"c"}, {"c", "a", "b"}} {
		app.state.CustomProviders[0].ModelFetch = &contracts.ModelFetch{ProviderID: "p", State: "ready", StartedAt: first.Add(time.Duration(i) * time.Second), Models: ids}
		app.syncModelFetchDialog()
		if len(state.fetchRows) != 3 || state.fetchRows[0].ID != "a" || state.fetchRows[2].ID != "c" || state.fetchLoading {
			t.Fatalf("refresh %d replaced the open selection: %+v", i, state.fetchRows)
		}
		if i == 0 {
			state.fetchRows[1].Checked = false
			state.fetchRows[2].Draft.context = "23456"
		}
		if state.fetchRows[1].Checked || state.fetchRows[2].Draft.context != "23456" {
			t.Fatal("lost draft")
		}
	}
}
