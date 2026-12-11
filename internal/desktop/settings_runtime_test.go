package desktop

import (
	"context"
	"fmt"
	"gcode/internal/assets"
	"reflect"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func runtimeSettingsTestApp(t *testing.T) (*App, *engine.Engine) {
	t.Helper()
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	app, err := New(core)
	if err != nil {
		core.Close()
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.state.Settings.General.Language = "en"
	settings := app.state.Settings
	if err := core.Execute(context.Background(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
		app.Close()
		t.Fatal(err)
	}
	app.state.Settings = settings
	app.authoritativeSettings = copySettings(settings)
	// This fixture renders settings without a native window. Keep the read-only
	// team catalog settled so its first-frame request cannot replace
	// test-owned language/model projections with a core snapshot.
	app.teamTemplatesUI.loadedKey = "global|"
	app.palette = design.Palette("gcode-dark", true)
	return app, core
}

func TestDataDirectorySettingsPendingRestartKeepsOriginalConversations(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.state.Runtime = &contracts.RuntimeInfo{
		DataDirectory:    "/original-runtime",
		PendingDirectory: "/next-runtime",
	}
	message := "The new directory takes effect after restart. Existing conversations stay in their original directories; no data is copied."
	for _, dark := range []bool{false, true} {
		for _, width := range []float64{900, 1320} {
			t.Run(fmt.Sprintf("dark-%t-width-%.0f", dark, width), func(t *testing.T) {
				theme := "gcode-light"
				if dark {
					theme = "gcode-dark"
				}
				app.palette = design.Palette(theme, dark)
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(app.palette.UI())
					app.dataDirectorySettings()
				}, float32(int(width)), 600)
				if !tt.HasText(message) || !tt.HasText("/original-runtime") {
					t.Fatalf("pending directory did not describe the active root and restart boundary: %v", tt.Texts())
				}
				if tt.HasText("Restart to copy data and use the new directory. The original directory is retained.") {
					t.Fatal("directory settings still promise to copy old data")
				}
				if app.runtimeUI.directory != "/next-runtime" {
					t.Fatal("pending root was not shown in the editable draft")
				}
			})
		}
	}
}

func TestGeneralSettingsDoNotOfferCustomWorktreeStorage(t *testing.T) {
	app, _ := settingsTestApp(t)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.generalSettings()
	}, 900, 1200)
	if tt.HasText("Custom worktree location") || tt.HasText("Worktree location") {
		t.Fatal("general settings still expose the removed worktree root")
	}
}

func TestGeneralSettingsWorktreeBranchPrefix(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark-%t", dark), func(t *testing.T) {
			app, backend := settingsTestApp(t)
			app.section = "General"
			app.palette = design.Palette("gcode-light", dark)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				app.settingsView()
			}, 690, 1000)
			for _, edit := range []struct{ input, want string }{
				{"team/task/", "team/task"}, {"bad prefix", "team/task"}, {"", ""},
			} {
				if err := tt.Click("Edit worktree branch prefix"); err != nil {
					t.Fatal(err)
				}
				if !tt.Focused("Edit worktree branch prefix") {
					t.Fatal("worktree branch prefix field did not receive focus")
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type(edit.input)
				if edit.input == "" {
					tt.Key(0, ui.KeyBackspace)
				}
				if err := tt.Click("Choose Language"); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeyEscape)
				snapshot, err := backend.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if got := snapshot.Settings.General.WorktreeBranchPrefix; got != edit.want {
					t.Fatalf("prefix after entering %q = %q, want %q", edit.input, got, edit.want)
				}
			}
		})
	}
}

func TestGeneralSettingsAutoArchive(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark-%t", dark), func(t *testing.T) {
			app, backend := settingsTestApp(t)
			app.section = "General"
			app.palette = design.Palette("gcode-light", dark)
			const title = "Auto-archive inactive chats"
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				app.settingsView()
			}, 900, 1200)
			if !tt.HasText(title) || !tt.HasText("Never") {
				t.Fatal("local settings did not show the default auto-archive choice")
			}
			for _, option := range []struct{ label, value string }{{"7 days", "7d"}, {"Never", ""}} {
				if err := tt.Click("Choose " + title); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click(option.label); err != nil {
					t.Fatal(err)
				}
				snapshot, err := backend.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if !tt.HasText(option.label) || snapshot.Settings.General.AutoArchiveAfter != option.value {
					t.Fatalf("auto-archive choice %q was not displayed and saved", option.label)
				}
			}
			app.setConnectionInfo(contracts.ConnectionInfo{ActiveURL: "http://remote.test"})
			tt.Frame()
			if tt.HasText(title) {
				t.Fatal("remote settings exposed the local auto-archive choice")
			}
		})
	}
}

func TestCustomProviderModelsHaveIndependentCapabilities(t *testing.T) {
	app, core := runtimeSettingsTestApp(t)
	app.addCustomProvider()
	app.runtimeUI.provider.Name = "User provider"
	app.runtimeUI.provider.BaseURL = "https://example.com/v1"
	app.runtimeUI.provider.Models = []model.Model{
		{ID: "deep", ContextWindow: 200000, MaxOutput: 16000, ReasoningLevels: []string{"low", "high"}},
		{ID: "plain", ContextWindow: 32000, MaxOutput: 4000},
	}
	app.markInlineProviderDirty()
	app.saveProviderSettings(app.runtimeUI.provider)
	if app.modelsUI.inlineError != "" {
		t.Fatalf("inline provider save failed: %s", app.modelsUI.inlineError)
	}
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.customProviderSettings() }, 900, 1200)
	if err := tt.Click("Edit model deep"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Model reasoning Max"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Save model"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if app.errorText != "" || len(snapshot.CustomProviders) != 1 {
		t.Fatalf("provider save failed: %s", app.errorText)
	}
	saved := snapshot.CustomProviders[0]
	first, second := saved.Provider.Models[0], saved.Provider.Models[1]
	if first.ID != "deep" || first.ContextWindow != 200000 || first.MaxOutput != 16000 || !slices.Equal(first.ReasoningLevels, []string{"low", "high", "max"}) {
		t.Fatalf("first model lost independent settings: %+v", first)
	}
	if second.ID != "plain" || second.ContextWindow != 32000 || second.MaxOutput != 4000 || len(second.ReasoningLevels) != 0 {
		t.Fatalf("capabilities leaked to the second model: %+v", second)
	}
	app.openSavedModel(saved.Provider.ID, "deep")
	app.modelsUI.draft.model.ReasoningLevels[0] = "medium"
	tt.Frame()
	if saved.Provider.Models[0].ReasoningLevels[0] != "low" {
		t.Fatal("editing mutated the authoritative provider before save")
	}
}

func TestRuntimeComposerDefaultsAndUnavailableReasoning(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.state.Runtime = &contracts.RuntimeInfo{}
	app.sessionID = "runtime-session"
	app.state.Providers = []contracts.Provider{{ID: "user", Name: "My provider"}}
	app.state.Models = []contracts.Model{
		{ID: "user/first", ProviderID: "user", Label: "First", ReasoningLevels: []string{"Low", "High", "Max"}},
		{ID: "user/second", ProviderID: "user", Label: "Second", ReasoningLevels: []string{"High", "XHigh"}},
		{ID: "user/plain", ProviderID: "user", Label: "Plain"},
	}
	app.modelID, app.reasoning = "user/first", ""
	app.normalizeReasoning()
	if app.reasoning != "Low" || app.modelLabel() != "First" {
		t.Fatalf("runtime default or label is wrong: %q / %q", app.reasoning, app.modelLabel())
	}
	app.reasoning = "removed-level"
	app.normalizeReasoning()
	var ctx *ui.Context
	tt := ui.NewTester(func() {
		c := ui.Current()
		ctx = c
		c.SetTheme(app.palette.UI())
		app.centralControls().modelTrigger()
		app.centralControls().reasoningTrigger()
	}, 900, 600)
	if app.reasoning != "removed-level" {
		t.Fatal("rendering silently replaced the saved reasoning")
	}
	if tt.HasText("Unavailable: removed-level") || tt.HasText("removed-level") {
		t.Fatal("model trigger displayed an unavailable reasoning summary")
	}
	if got := app.centralControls().reasoningChoice().label(); got != "Unavailable: removed-level" {
		t.Fatalf("compact reasoning misrepresented an unavailable level: %q", got)
	}
	ctx.Post(func() {
		app.reasoning = "High"
		app.centralControls().refreshModelRows()
	})
	tt.Frame()
	if !tt.HasText("High") {
		t.Fatal("model trigger omitted a configured reasoning level")
	}
	ctx.Post(func() {
		app.reasoning = ""
		app.modelID = "user/plain"
		app.centralControls().refreshModelRows()
	})
	tt.Frame()
	if tt.HasText("Max") || tt.HasText("Reasoning effort") {
		t.Fatal("reasoning controls appeared for an unconfigured model")
	}
	app.state.Runtime = nil
	app.modelID, app.reasoning = "user/first", ""
	app.normalizeReasoning()
	if app.reasoning != "High" {
		t.Fatal("historical mock fixture default changed")
	}
}

func TestRuntimeComposerSwitchSelectsFirstConfiguredLevel(t *testing.T) {
	app, core := runtimeSettingsTestApp(t)
	provider := model.Provider{ID: "user", Name: "My provider", Protocol: model.Responses, BaseURL: "https://example.com/v1", Models: []model.Model{
		{ID: "first", ReasoningLevels: []string{"low", "high", "max"}},
		{ID: "second", ReasoningLevels: []string{"high", "xhigh"}},
		{ID: "plain"},
	}}
	if err := core.Execute(context.Background(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(context.Background())
	app.apply(snapshot)
	app.modelID, app.reasoning = "user/first", "Max"
	app.setModelMenu(false)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Justify(s.End)).Children(func() {
			app.centralControls().modelTrigger()
			app.centralControls().reasoningTrigger()
		})
	}, 900, 600)
	if err := tt.Click("Select model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Select model second"); err != nil {
		t.Fatal(err)
	}
	if app.modelID != "user/second" || app.reasoning != "High" {
		t.Fatalf("switch retained another model's intensity: %q / %q", app.modelID, app.reasoning)
	}
	if err := tt.Click("Select model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Select model plain"); err != nil {
		t.Fatal(err)
	}
	if app.modelID != "user/plain" || app.reasoning != "" {
		t.Fatal("switch to a model without reasoning retained intensity")
	}
	if _, ok := tt.Find("Reasoning effort"); ok {
		t.Fatal("a model without reasoning exposed its effort slider")
	}
}

func TestModelPickerManagementEntryDoesNotSelectModel(t *testing.T) {
	app, core := runtimeSettingsTestApp(t)
	for _, id := range []string{"first", "second"} {
		provider := model.Provider{ID: id, Name: id, Protocol: model.Chat, BaseURL: "http://127.0.0.1:1/v1",
			Models: []model.Model{{ID: "folder/model"}}}
		if err := core.Execute(context.Background(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
			t.Fatal(err)
		}
	}
	before, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	app.apply(before)
	app.modelID = "first/folder/model"
	app.modelProvider = "second"
	app.setModelMenu(true)
	tt := ui.NewTester(app.View, 1320, 880)
	tt.Frame()
	if err := tt.Click("Model management"); err != nil {
		t.Fatal(err)
	}
	if app.route != "settings" || app.section != "Model settings" {
		t.Fatalf("model management did not open settings: route=%q section=%q", app.route, app.section)
	}
	if app.modelID != "first/folder/model" || app.modelMenuOpen() {
		t.Fatal("model management selected another chat model or retained its picker")
	}
	after, err := core.Snapshot(context.Background())
	if err != nil || !reflect.DeepEqual(before.Settings.ModelPicker, after.Settings.ModelPicker) {
		t.Fatalf("opening settings changed model selection preferences: %v", err)
	}
}

func TestUnconfiguredComposerOpensModelSettingsDirectly(t *testing.T) {
	app, _ := runtimeSettingsTestApp(t)
	app.navigate("chat")
	tt := ui.NewTester(app.View, 900, 600)
	if !tt.HasText("Configure models") || tt.HasText("No models configured") {
		t.Fatalf("unconfigured composer has the wrong entry: %v", tt.Texts())
	}
	if err := tt.Click("Configure models"); err != nil {
		t.Fatal(err)
	}
	if app.route != "settings" || app.section != "Model settings" || app.modelMenuOpen() {
		t.Fatalf("entry did not open model settings directly: route=%q section=%q menu=%v", app.route, app.section, app.modelMenuOpen())
	}
}
