package desktop

import (
	"encoding/json"
	"gcode/internal/model"
	"gcode/internal/modelcatalog"
	"net/http"
	"net/http/httptest"

	"fmt"
	"gcode/internal/contracts"

	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func catalogApp(t *testing.T) *App {
	t.Helper()
	a := testApp(t)
	addTeamCatalog(t, a)
	return a
}

func addTeamCatalog(t *testing.T, a *App) {
	t.Helper()
	models := []model.Model{
		{ID: "Pro", ReasoningLevels: []string{"low", "medium", "high", "xhigh"}},
		{ID: "Code", ReasoningLevels: []string{"low", "high"}},
	}
	for i := range 6 {
		models = append(models, model.Model{ID: fmt.Sprintf("Model-%d", i)})
	}
	savePickerProvider(t, a, "team", "Team", models)
	a.apply(desktopSnapshot(t, a.service, a.sessionID))
}

func savePickerProvider(t *testing.T, a *App, id, name string, models []model.Model) {
	t.Helper()
	provider := model.Provider{ID: id, Name: name, Protocol: model.Chat, BaseURL: a.state.CustomProviders[0].Provider.BaseURL, Models: models}
	var version uint64
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID == id {
			version = contracts.ProviderConfigurationVersion(config.Provider, config.HasAPIKey)
		}
	}
	desktopExecute(t, a.service, contracts.SaveProvider{Version: version, Provider: &contracts.ProviderInput{Provider: provider}})
}

func startPickerTurn(t *testing.T, a *App, id string) {
	t.Helper()
	desktopExecute(t, a.service, contracts.SendMessage{SessionID: id, Text: "Review these changes"})
	a.apply(awaitDesktopSnapshot(t, a.service, id, func(s contracts.Snapshot) bool {
		for _, session := range s.Sessions {
			if session.ID == id {
				return session.Status == contracts.Working
			}
		}
		return false
	}))
}

func turnCatalogApp(t *testing.T) *App {
	t.Helper()
	release := make(chan struct{})
	a := projectApp(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-release:
			completeChat(w, r)
		}
	})
	t.Cleanup(func() { close(release) })
	addTeamCatalog(t, a)
	a.selectSession(a.state.Sessions[0].ID)
	return a
}

func chooseTeamModel(t *testing.T, control *composerController) {
	t.Helper()
	control.browseModelProvider("team")
	rows := control.modelRows()
	for i, row := range rows {
		if row.model.ID == "team/Pro" {
			control.activateModelRow(rows, i)
			return
		}
	}
	t.Fatal("configured provider is unavailable")
}

func TestCaptureModelPickerAudit(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		a := modelSurfaceTestApp(t, appearance)
		a.setEffortMenu(false)
		tt := ui.NewTester(a.View, 1320, 880)
		if err := tt.Click("Select model"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		panel, ok := tt.Find("Model picker")
		if !ok || !tt.HasText("Team") || panel.W <= 0 || panel.H <= 0 {
			t.Fatalf("%s model menu missing after opening: %+v", appearance, panel)
		}
		writeModelSurfaceEvidence(t, "model-list-"+appearance, tt, map[string]any{"popup": panel})
		tt.Close()
	}
}

func clickAccessible(tt *ui.Tester, role ui.AccessRole, name string) error {
	info, ok := tt.AccessByRole(role, name)
	if !ok {
		return fmt.Errorf("ui: no accessible role %d named %q", role, name)
	}
	if info.Bounds.W <= 0 || info.Bounds.H <= 0 {
		return fmt.Errorf("ui: accessible role %d named %q has no visible area: %+v", role, name, info.Bounds)
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	return nil
}

func rightClickAccessible(tt *ui.Tester, role ui.AccessRole, name string) error {
	info, ok := tt.AccessByRole(role, name)
	if !ok {
		return fmt.Errorf("ui: no accessible role %d named %q", role, name)
	}
	if info.Bounds.W <= 0 || info.Bounds.H <= 0 {
		return fmt.Errorf("ui: accessible role %d named %q has no visible area: %+v", role, name, info.Bounds)
	}
	tt.RightClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	return nil
}

func openTestModelList(tt *ui.Tester, label string) error {
	if err := tt.Click(label); err != nil {
		return err
	}
	// Exercise the preserved explicit search path even for small catalogs.
	tt.Key(ui.Cmd, ui.KeyF)
	return nil
}

func TestModelPickerUnifiedNavigation(t *testing.T) {
	a := catalogApp(t)
	tt := ui.NewTester(a.View, 900, 600)
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("Search models") {
		t.Fatal("explicit search did not focus")
	}
	if _, ok := tt.Find("Change model"); ok {
		t.Fatal("removed intermediate page remains")
	}
	if err := tt.Click("Team"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Code")
	tt.Key(0, ui.KeyEnter)
	if a.modelID != "team/Code" || a.modelMenuOpen() {
		t.Fatal("selection did not commit and dismiss")
	}
	if err := tt.Click("Select model"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if a.modelMenuOpen() {
		t.Fatal("Escape did not close the menu directly")
	}
	payload, _ := json.Marshal(a.state.Settings.General)
	if strings.Contains(string(payload), "compactModelPicker") {
		t.Fatal("removed setting is persisted")
	}
}

func TestModelPickerProviderFiltersDoNotChangeSelection(t *testing.T) {
	a := catalogApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	before := a.modelID
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Team"); err != nil {
		t.Fatal(err)
	}
	if a.modelID != before {
		t.Fatal("filter changed committed model")
	}
	for _, row := range a.modelRows() {
		if row.provider.ID != "team" {
			t.Fatal("provider filter mixed scopes")
		}
	}
	if err := tt.Click("Select model Pro"); err != nil {
		t.Fatal(err)
	}
	if a.modelID != "team/Pro" || a.modelMenuOpen() {
		t.Fatal("model click failed to commit and dismiss")
	}
	if err := tt.Click("Select model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Model management"); err != nil {
		t.Fatal(err)
	}
	if a.route != "settings" || a.section != "Model settings" || a.modelID != "team/Pro" {
		t.Fatal("model settings entry changed the selected model or failed to navigate")
	}

}

func TestCaptureModelCatalogAudit(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, tc := range []struct {
			state contracts.ModelCatalogStatus
			want  string
		}{
			{contracts.CatalogLoading, "Loading models"},
			{contracts.CatalogError, "Retry"},
			{contracts.CatalogEmpty, "Configure models"},
			{contracts.CatalogNoAgents, "Add provider"},
		} {
			t.Run(mode+"/"+string(tc.state), func(t *testing.T) {
				a := catalogApp(t)
				a.state.Settings.Appearance.Mode = mode
				a.state.Settings.Appearance.ThemeID = "gcode-" + mode
				a.state.Settings.Appearance.ReduceMotion = true
				if tc.state != contracts.CatalogNoAgents {
					a.state.ModelCatalog = contracts.ModelCatalogState{State: tc.state}
					if tc.state == contracts.CatalogError {
						a.state.ModelCatalog.Error = "The model catalog could not be loaded."
					} else {
						a.state.Models = nil
						a.modelID = ""
					}
				}
				tt := ui.NewTester(a.View, 1320, 880)
				t.Cleanup(tt.Close)
				if tc.state != contracts.CatalogEmpty {
					if err := tt.Click("Select model"); err != nil {
						t.Fatal(err)
					}
				}
				// With no provider the trigger opens settings. The in-menu prompt
				// occurs when the last provider disappears from an open list.
				if tc.state == contracts.CatalogNoAgents {
					snapshot := a.state
					snapshot.Revision++
					snapshot.Providers, snapshot.Models = nil, nil
					snapshot.ModelCatalog = contracts.ModelCatalogState{State: tc.state}
					a.apply(snapshot)
				}
				tt.Advance(time.Second)
				if !tt.HasText(tc.want) || a.modelMenuOpen() != (tc.state != contracts.CatalogEmpty) {
					t.Fatalf("expected %s, got %v", tc.want, tt.Texts())
				}
				writeModelSurfaceEvidence(t, "catalog-"+string(tc.state)+"-"+mode, tt, map[string]any{"status": tc.state, "visible": tc.want})
			})
		}
	}
}

func TestModelPickerBoundsAtWindowEdges(t *testing.T) {
	for _, size := range [][2]int{{900, 600}, {1320, 880}, {1600, 1000}} {
		a := catalogApp(t)
		a.selectSession(a.state.Sessions[0].ID)
		a.files, a.right = true, true
		tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
		if err := openTestModelList(tt, "Select model"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		r, ok := tt.Find("Model picker")
		anchor, _ := tt.Find("Select model")
		maxWidth := min(modelPickerMaxWidth, float32(size[0]-16))
		if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size[0]) || r.Y+r.H > anchor.Y || r.W <= 0 || r.W > maxWidth+.5 {
			t.Fatalf("popup escaped %v: %+v anchor=%+v", size, r, anchor)
		}
	}
}

func TestModelPickerVirtualizesLargeCatalogAndNoResults(t *testing.T) {
	a := testApp(t)
	models := make([]model.Model, 7000)
	for i := range models {
		models[i].ID = fmt.Sprintf("Model %04d with a long descriptive name that must stay on a single row", i)
	}
	savePickerProvider(t, a, "local", "Local", models)
	a.apply(desktopSnapshot(t, a.service))
	a.modelID = ""
	a.restoreModelSelection()
	tt := ui.NewTester(a.View, 900, 600)
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	first, last := a.modelFirstVisible, a.modelLastVisible
	if last-first > 12 {
		t.Fatalf("large model catalog was not virtualized: %d..%d", first, last)
	}
	tt.Type("missing-model")
	if !tt.HasText("No models found") || a.modelCursor != -1 {
		t.Fatalf("search empty state: query=%q cursor=%d message=%v", a.modelQuery, a.modelCursor, tt.HasText("No models found"))
	}
	tt.Key(0, ui.KeyEnter)
	if a.modelID != "local/"+models[0].ID {
		t.Fatal("empty search selected a model")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Model 6999")
	tt.Key(0, ui.KeyEnter)
	if a.modelID != "local/"+models[6999].ID {
		t.Fatalf("large catalog result did not activate: %s", a.modelID)
	}
}

func TestInitialModelResolutionStaysWithinPreferredProvider(t *testing.T) {
	for _, memory := range []string{"", "removed-model"} {
		a := catalogApp(t)
		a.state.Settings.ModelPicker.ProviderID = "team"
		a.state.Settings.ModelPicker.Selections = map[string]contracts.ModelSelection{"team": {ModelID: memory}}
		a.modelID = ""
		a.restoreModelSelection()
		if a.selectedModel().ProviderID != "team" {
			t.Fatalf("preferred provider silently changed: %s", a.modelID)
		}
	}
}

func TestUnresolvedModelCannotSilentlySendDefaultAndRetryResolvesIt(t *testing.T) {
	a := catalogApp(t)
	a.state.Models = nil
	a.state.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogError, Error: "Model catalog unavailable"}
	a.state.Settings.ModelPicker.ProviderID = "team"
	a.saveSettings()
	a.state.Models = nil
	a.state.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogError, Error: "Unavailable"}
	a.modelID = ""
	a.restoreModelSelection()
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Keep this task for Team")
	count := len(a.state.Sessions)
	tt.Key(0, ui.KeyEnter)
	if len(a.state.Sessions) != count || a.draft != "Keep this task for Team" || a.modelID != "" {
		t.Fatal("unresolved catalog sent a default model or discarded the draft")
	}
	a.dispatch(contracts.RefreshModelCatalog{})
	if a.selectedModel().ProviderID != "team" {
		t.Fatalf("retry did not resolve the preferred provider: %s", a.modelID)
	}
}

func TestStandardPickerReopensOnCurrentProviderAndAllowsLiveSwitch(t *testing.T) {
	a := catalogApp(t)
	secondID := a.state.Sessions[1].ID
	a.selectSession(a.state.Sessions[0].ID)
	a.modelProvider = "local"
	sendDesktopMessage(t, a, secondID, "Review the changes.")
	for i := range a.state.Sessions {
		if a.state.Sessions[i].ID == secondID {
			a.state.Sessions[i].ModelID = "team/Pro"
			a.state.Sessions[i].Status = contracts.Working
		}
	}
	a.selectSession(secondID)
	tt := ui.NewTester(a.View, 1320, 880)
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	rows := a.modelRows()
	if len(rows) == 0 {
		t.Fatal("old provider filter hid the active session's models")
	}
	for _, row := range rows {
		if row.model.ProviderID != "team" {
			t.Fatal("reopened picker did not start on the selected provider")
		}
	}
	if err := tt.Click("Local"); err != nil {
		t.Fatal("running session hid another provider:", err)
	}
	if len(a.modelRows()) == 0 || a.modelRows()[0].model.ProviderID != "local" {
		t.Fatal("running session cannot browse another provider")
	}
	if err := tt.Click("Select model assistant"); err != nil {
		t.Fatal(err)
	}
	if a.modelID != "local/assistant" || a.errorText != "" {
		t.Fatalf("live provider choice failed: model=%s, error=%s", a.modelID, a.errorText)
	}
}

func TestIndependentReasoningPickerAndModelSelection(t *testing.T) {
	a := catalogApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Select reasoning effort"); err != nil {
		t.Fatal(err)
	}
	if a.modelMenuOpen() || !a.effortMenuOpen() {
		t.Fatal("reasoning control opened the model list")
	}
	if err := tt.Click("Reasoning effort"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	if a.reasoning != "Max" {
		t.Fatal("slider did not update effort")
	}
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	if a.effortMenuOpen() || !a.modelMenuOpen() {
		t.Fatal("model list did not replace reasoning popup")
	}
	if _, ok := tt.Find("Reasoning effort"); ok {
		t.Fatal("model list still contains reasoning slider")
	}
	if err := tt.Click("Team"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Select model Pro"); err != nil {
		t.Fatal(err)
	}
	if a.modelID != "team/Pro" || a.reasoning == "Max" || a.modelMenuOpen() {
		t.Fatal("model choice retained incompatible effort or open list")
	}
}

func TestModelSearchMatchesProviderName(t *testing.T) {
	a := catalogApp(t)
	a.modelProvider, a.modelQuery = "team", "team"
	if len(a.modelRows()) == 0 {
		t.Fatal("search did not match provider name")
	}
	for _, row := range a.modelRows() {
		if row.provider.ID != "team" {
			t.Fatal("search mixed provider scopes")
		}
	}
}

func TestModelPickerRemovedFavoriteAndNumberShortcuts(t *testing.T) {
	a := catalogApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	before := a.modelID
	settingsBefore, _ := json.Marshal(a.state.Settings.ModelPicker)
	tt.Key(0, ui.KeyDown)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	for key := ui.Key1; key <= ui.Key9; key++ {
		tt.Key(ui.Cmd, key)
	}
	settingsAfter, _ := json.Marshal(a.state.Settings.ModelPicker)
	if a.modelID != before || string(settingsBefore) != string(settingsAfter) {
		t.Fatal("removed picker shortcuts changed model configuration")
	}
	if tt.HasText("Favorites") || strings.Contains(string(settingsAfter), "favorites") {
		t.Fatal("model favorites remain in the UI or settings")
	}
}

func TestModelProviderChangesDuringActiveTurn(t *testing.T) {
	for _, status := range []contracts.SessionStatus{contracts.Working, contracts.AwaitingInput} {
		var a *App
		if status == contracts.Working {
			a = turnCatalogApp(t)
			startPickerTurn(t, a, a.sessionID)
		} else {
			a = pagedQuestionApp(t)
			addTeamCatalog(t, a)
		}
		provider := a.selectedModel().ProviderID
		for _, row := range a.modelRows() {
			if row.model.ProviderID != provider {
				t.Fatal("provider filter mixed models")
			}
		}
		chooseTeamModel(t, a.centralControls())
		if a.selectedModel().ProviderID != "team" || a.errorText != "" {
			t.Fatal("active turn blocked provider selection")
		}
	}
}

func TestModelPickerPreservesShellFillAndProviderChoice(t *testing.T) {
	a := catalogApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	before := tt.Image().RGBAAt(800, 200)
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Image().RGBAAt(800, 200); got != before {
		t.Fatalf("model list changed the shell fill: %v -> %v", before, got)
	}
	if err := tt.Click("Team"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Select model Pro"); err != nil {
		t.Fatal(err)
	}
	fresh, err := New(a.service)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fresh.Close)
	if fresh.modelID != "team/Pro" || fresh.reasoning != a.reasoning {
		t.Fatalf("new view lost provider memory: %s / %s", fresh.modelID, fresh.reasoning)
	}
}

func TestModelCatalogLoadingErrorRetryAndNoAgents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"local":{"api":"https://local.example/v1","models":{"assistant":{"id":"assistant","limit":{"context":64000,"output":4000}}}}}`)
	}))
	t.Cleanup(server.Close)
	catalog, err := modelcatalog.Open(modelcatalog.Options{Directory: t.TempDir(), URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	a, core := settingsAppForCore(t, desktopCoreWithCatalog(t, catalog))
	provider := model.Provider{ID: "local", Name: "Local", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "assistant"}}}
	desktopExecute(t, core, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	a.apply(desktopSnapshot(t, core))
	a.state.Settings.Appearance.ReduceMotion = true
	a.saveSettings()
	// The skeleton waits for the remote catalog only while no model is
	// configured at all; an existing list keeps rendering during loading.
	models := a.state.Models
	a.state.Models = nil
	a.state.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogLoading}
	var ctx *ui.Context
	tt := ui.NewTester(func() {
		ctx = ui.Current()
		a.View()
	}, 900, 600)
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Loading models") || tt.HasText("Search models") {
		t.Fatal("loading catalog did not replace the unstable list chrome")
	}
	before := tt.Image().RGBAAt(500, 100)
	tt.Advance(3 * time.Second)
	if before != tt.Image().RGBAAt(500, 100) {
		t.Fatal("reduced-motion catalog changed its shell fill")
	}
	ctx.Post(func() {
		a.state.Models = models
		a.state.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogError, Error: "The model catalog could not be loaded."}
		a.publishTranscriptUpdates()
	})
	tt.Frame()
	if !tt.HasText(a.state.ModelCatalog.Error) {
		t.Fatal("catalog error missing")
	}
	// The replacement panel is mounted before its first layout.
	tt.Frame()
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	snapshot := awaitDesktopSnapshot(t, a.service, "", func(s contracts.Snapshot) bool {
		return s.ModelCatalog.State == contracts.CatalogReady
	})
	ctx.Post(func() { a.apply(snapshot) })
	tt.Frame()
	if a.state.ModelCatalog.State != contracts.CatalogReady || !tt.HasText("assistant") {
		t.Fatalf("retry did not restore the catalog: %v error %q open %v texts %v", a.state.ModelCatalog, a.errorText, a.modelMenuOpen(), tt.Texts())
	}
	snapshot = a.state
	snapshot.Revision++
	snapshot.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogNoAgents}
	snapshot.Providers = nil
	snapshot.Models = nil
	ctx.Post(func() { a.apply(snapshot) })
	tt.Frame()
	if !tt.HasText("Add your provider to start a conversation.") || !tt.HasText("Add provider") {
		t.Fatal("no agents state missing")
	}
	a.setModelMenu(false)
	tt.Frame()
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Keep my draft")
	count := len(a.state.Sessions)
	tt.Key(0, ui.KeyEnter)
	if len(a.state.Sessions) != count || a.draft != "Keep my draft" {
		t.Fatal("no-agents send lost the draft or created a session")
	}
}

func TestProjectModelPickerUsesScopedCatalog(t *testing.T) {
	for _, scheme := range []string{"light", "dark"} {
		t.Run(scheme, func(t *testing.T) {
			a := testApp(t)
			project := a.state.Projects[0]
			root := filepath.Join(project.Path, ".gcode")
			if err := os.MkdirAll(root, 0700); err != nil {
				t.Fatal(err)
			}
			provider := a.state.CustomProviders[0].Provider
			provider.Name = "Project team"
			provider.Models = []model.Model{{ID: "project-small", ReasoningLevels: []string{"low"}}, {ID: "project-large", ReasoningLevels: []string{"high"}}}
			data, err := json.Marshal([]model.Provider{provider})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "models.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			desktopExecute(t, a.service, contracts.RefreshModelCatalog{ProjectID: project.ID})
			a.apply(desktopSnapshot(t, a.service))
			a.state.Settings.Appearance.Mode = scheme
			a.newProjectConversation(project.ID)
			tt := ui.NewTesterWith(a.View, 900, 620, ui.TesterOptions{Dark: scheme == "dark"})
			if a.modelID != "local/project-small" || a.reasoning != "Low" {
				t.Fatalf("project defaults: %s, %s", a.modelID, a.reasoning)
			}
			if err := openTestModelList(tt, "Select model"); err != nil {
				t.Fatal(err)
			}
			tt.Type("project-large")
			tt.Key(0, ui.KeyEnter)
			if a.modelID != "local/project-large" || a.reasoning != "High" || a.modelMenuOpen() {
				t.Fatalf("project model not selected: %s %s", a.modelID, a.reasoning)
			}
			a.clearComposerProject()
			if a.modelID != "local/assistant" {
				t.Fatalf("project model leaked into regular conversations: %s", a.modelID)
			}
			if options := a.sideControls(a.state.Sessions[0].ID, &sideComposerState{}).modelChoices(); len(options.Models) != 2 || options.Models[0].Label != "project-small" {
				t.Fatal("side chat lost project models")
			}
		})
	}
}

func TestModelPickerSkipsProvidersWithoutSelectableModels(t *testing.T) {
	a := testApp(t)
	savePickerProvider(t, a, "empty", "Empty group", nil)
	savePickerProvider(t, a, "inactive", "Inactive models", []model.Model{{ID: "off", Disabled: true}})
	for _, p := range []model.Provider{
		{ID: "draft", Name: "Draft group", Protocol: model.Chat, Models: []model.Model{{ID: "draft-model"}}},
		{ID: "disabled", Name: "Disabled group", Disabled: true, Protocol: model.Chat, BaseURL: "https://example.test", Models: []model.Model{{ID: "disabled-model"}}},
	} {
		desktopExecute(t, a.service, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: p}})
	}
	a.apply(desktopSnapshot(t, a.service, a.sessionID))
	if len(a.state.CustomProviders) != 5 || len(a.state.Models) != 1 {
		t.Fatalf("settings providers=%d, selectable models=%d", len(a.state.CustomProviders), len(a.state.Models))
	}
	check := func(tt *ui.Tester) {
		t.Helper()
		for _, label := range []string{"Empty group", "Inactive models", "Draft group", "Disabled group"} {
			if tt.HasText(label) {
				t.Errorf("model menu contains %q", label)
			}
		}
		if !tt.HasText(a.state.CustomProviders[0].Provider.Name) {
			t.Fatal("configured provider missing")
		}
	}
	tt := ui.NewTester(a.View, 900, 620)
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	check(tt)
	tt.Key(0, ui.KeyEscape)
	settings := ui.NewTester(func() {
		ui.Current().SetTheme(a.palette.UI())
		a.generalSettings()
	}, 650, 1100)
	if err := settings.Click("Thread naming model"); err != nil {
		t.Fatal(err)
	}
	check(settings)
}

func TestNoSelectableModelsOpensConfiguration(t *testing.T) {
	a := testApp(t)
	savePickerProvider(t, a, "local", "Draft provider", nil)
	a.apply(desktopSnapshot(t, a.service))
	a.newProjectConversation("")
	tt := ui.NewTester(a.View, 900, 620)
	if err := tt.Click("Configure models"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Draft provider") || !tt.HasText("Add model") {
		t.Fatal("provider settings did not retain the empty provider")
	}
}

func TestModelPickerDropsEmptyGroupDuringConversation(t *testing.T) {
	a := catalogApp(t)
	child := createSideSession(t, a)
	side := a.sideComposer(child.ID)
	side.modelID = child.ModelID
	tt := ui.NewTester(a.View, 900, 620)
	if err := tt.Click("Select model"); err != nil {
		t.Fatal(err)
	}
	id := a.modelID
	localName := a.state.CustomProviders[0].Provider.Name
	savePickerProvider(t, a, "local", localName, nil)
	a.apply(desktopSnapshot(t, a.service, a.sessionID))
	tt.Frame()
	if tt.HasText(localName) || !tt.HasText("Team") || !tt.HasText("Pro") || a.modelID != id {
		t.Fatalf("stale or implicitly changed model selection: %q, %v", a.modelID, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	holdDesktopJobs(t, a)
	for _, last := range []bool{false, true} {
		if last {
			savePickerProvider(t, a, "team", "Team", nil)
			a.apply(desktopSnapshot(t, a.service, a.sessionID))
			tt.Frame()
			if !tt.HasText("Configure models") {
				t.Error("missing configuration action")
			}
		}
		a.draft, side.Draft = "keep main", "keep side"
		if a.sendBlockReason() == "" || a.send(a.draft, "") || a.draft != "keep main" {
			t.Fatal("missing model allowed the main send or lost input")
		}
		if a.sendSideMessage(child, side, side.Draft, "") || side.Draft != "keep side" || side.Pending != nil {
			t.Fatal("missing model allowed the side send or lost input")
		}
	}
}
