package desktop

import (
	"context"
	"errors"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSubagentSettingsShowsSourceTagsInOneList(t *testing.T) {
	app := testApp(t)
	app.state.Settings.Subagents = append(app.state.Settings.Subagents, contracts.SubagentProfile{ID: "my-reviewer", Name: "My reviewer"})
	app.state.UserResources.GlobalAgents.Items = []contracts.GlobalResource{{ID: "shared-reviewer", Name: "Shared reviewer"}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.subagentSettings()
	}, 800, 900)
	tt.Frame()
	for _, label := range []string{"Built-in", "Custom", "Global", "My reviewer", "Shared reviewer"} {
		if !tt.HasText(label) {
			t.Errorf("unified subagent list is missing %q", label)
		}
	}
	for _, label := range []string{"Custom subagents", "Global subagents", "File agent models"} {
		if tt.HasText(label) {
			t.Errorf("unexpected separate section %q", label)
		}
	}
}

func TestCustomSubagentToolsAreProgressiveAndValidateEmptySelection(t *testing.T) {
	app, core := settingsTestApp(t)
	app.editSubagent(nil)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16)).Children(func() { app.subagentSettings() })
	}, 1000, 1000)
	if _, present := tt.Find("Available tools read"); present {
		t.Fatal("inherited tools expose unnecessary checkboxes")
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Enter a subagent name.", "Enter a subagent description.", "Enter a system prompt."} {
		if !tt.HasText(text) {
			t.Errorf("missing field-specific validation: %s", text)
		}
	}
	app.runtimeUI.subagent.Name, app.runtimeUI.subagent.Description, app.runtimeUI.subagent.Prompt = "Reader", "Read evidence", "Report the relevant paths."
	tt.Frame()
	chooseTools := func(label string) {
		t.Helper()
		if err := tt.Click("Tool access"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	chooseTools("Custom tools")
	if !app.runtimeUI.subagentToolsCustom || !slices.Equal(app.runtimeUI.subagent.Tools, customSubagentTools) {
		t.Fatal("custom mode did not start with the visible default tools selected")
	}
	for _, tool := range customSubagentTools {
		if err := tt.Click("Available tools " + tool); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Select at least one tool.") || !app.runtimeUI.subagentVisibility().Peek() {
		t.Fatal("empty explicit tools were saved as unrestricted inheritance")
	}
	if err := tt.Click("Available tools read"); err != nil {
		t.Fatal(err)
	}
	chooseTools("All default tools")
	if _, present := tt.Find("Available tools read"); present {
		t.Fatal("switching back to default tools did not collapse the tool grid")
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(context.Background())
	profile := snapshot.Settings.Subagents[len(snapshot.Settings.Subagents)-1]
	if app.runtimeUI.subagentVisibility().Peek() || profile.Name != "Reader" || len(profile.Tools) != 0 {
		t.Fatal("default tool mode did not persist inheritance and return to the list")
	}
}

func TestCustomSubagentPendingSaveAndFailureRetainDraft(t *testing.T) {
	app, core := settingsTestApp(t)
	app.editSubagent(nil)
	app.runtimeUI.subagent.Name, app.runtimeUI.subagent.Description, app.runtimeUI.subagent.Prompt = "Queued", "Retain draft", "Investigate without losing this draft."
	holdDesktopJobs(t, app)
	var ctx *ui.Context
	tt := ui.NewTester(func() {
		c := ui.Current()
		ctx = c
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16)).Children(func() { app.subagentSettings() })
	}, 1000, 1000)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	finishQueued[contracts.UpdateSettings](t, app, errors.New("settings unavailable"))
	app.jobs = nil
	app.apply(desktopSnapshot(t, app.service))
	tt.Frame()

	if app.runtimeUI.subagentPendingID != "" || !app.runtimeUI.subagentVisibility().Peek() ||
		app.runtimeUI.subagent.Name != "Queued" || app.runtimeUI.subagentError == "" {
		t.Fatal("failed save lost the editor draft or error")
	}
	snapshot, _ := core.Snapshot(context.Background())
	if len(snapshot.Settings.Subagents) != len(contracts.DefaultSubagentProfiles()) {
		t.Fatal("failed save reached the real core")
	}
	// Component tests drive the pending projection without a fake native
	// Window. The real asynchronous event path is exercised by native E2E.
	ctx.Post(func() {
		app.runtimeUI.subagentPendingID = "retry"
		app.runtimeUI.subagentPendingProfile = app.runtimeUI.subagent.ID
		app.runtimeUI.refreshSubagent()
	})
	tt.Frame()
	if !tt.HasText("Saving…") {
		t.Fatal("pending save has no visible progress")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if !app.runtimeUI.subagentVisibility().Peek() {
		t.Fatal("Cancel discarded a draft while it was being saved")
	}
	app.subagentCommandFinished(contracts.UpdateSettings{ID: "obsolete"}, errors.New("late failure"))
	if app.runtimeUI.subagentPendingID != "retry" {
		t.Fatal("obsolete completion settled a newer save")
	}
	ctx.Post(func() {
		app.runtimeUI.subagentPendingID = ""
		app.runtimeUI.refreshSubagent()
		app.service = core
	})
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if app.runtimeUI.subagentVisibility().Peek() || !tt.HasText("Queued") || app.runtimeUI.subagentError != "" {
		t.Fatal("successful retry did not return to the saved list")
	}
}

func TestCustomSubagentEditorLayoutAcrossWindowsAndThemes(t *testing.T) {
	for _, test := range []struct {
		name, language string
		width          int
		dark           bool
	}{
		{name: "wide-light", language: "en", width: 1320},
		{name: "wide-dark", language: "zh-CN", width: 1320, dark: true},
		{name: "narrow-light", language: "zh-CN", width: 900},
		{name: "narrow-dark", language: "en", width: 900, dark: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, _ := settingsTestApp(t)
			app.route, app.section = "settings", "Subagents"
			app.state.Settings.General.Language = test.language
			app.state.Settings.Appearance.Mode = "Light"
			if test.dark {
				app.state.Settings.Appearance.Mode = "Dark"
			}
			app.state.Providers = []contracts.Provider{{ID: "custom", Name: "Development"}}
			app.state.Models = []contracts.Model{{ID: "custom/model", ProviderID: "custom", Label: "Reasoning model", ReasoningLevels: []string{"Low", "High", "Max"}}}
			profile := contracts.SubagentProfile{ID: "reviewer", Name: "Code reviewer", Description: "Inspect the implementation and report actionable findings.",
				Prompt: "Read the changed files and verify the result.", Model: &contracts.ModelSelection{ModelID: "custom/model", Reasoning: "High"}}
			app.state.Settings.Subagents = append(app.state.Settings.Subagents, profile)
			builtin := contracts.DefaultSubagentProfiles()[0]
			builtin.Model = profile.Model
			app.storeSubagentProfile(builtin)
			list := ui.NewTester(app.View, float32(test.width), 1000)
			list.SetLocale(test.language)
			nameLabel := builtin.ID
			modelBounds, modelOK := list.Find(app.t("Subagent model") + " " + nameLabel)
			reasoningBounds, reasoningOK := list.Find(app.t("Subagent reasoning level") + " " + nameLabel)
			switchBounds, switchOK := list.Find(app.t("Enable") + " " + nameLabel)
			for _, rect := range []ui.Rect{modelBounds, reasoningBounds, switchBounds} {
				if rect.W <= 0 || rect.H <= 0 || rect.X < 20 || rect.X+rect.W > float32(test.width) {
					t.Fatalf("built-in row control missing or clipped: %+v", rect)
				}
			}
			if !modelOK || !reasoningOK || !switchOK {
				t.Fatal("built-in row controls are missing")
			}
			if test.width == 1320 && (modelBounds.X+modelBounds.W > reasoningBounds.X || reasoningBounds.X+reasoningBounds.W > switchBounds.X ||
				math.Abs(float64(modelBounds.Y-reasoningBounds.Y)) > 1) {
				t.Fatalf("built-in row controls are misaligned: model=%+v reasoning=%+v switch=%+v", modelBounds, reasoningBounds, switchBounds)
			}
			app.editSubagent(&profile)
			tt := ui.NewTester(app.View, float32(test.width), 1000)
			tt.SetLocale(test.language)
			bounds := map[string]ui.Rect{}
			for _, key := range []string{"Subagent name", "Subagent model", "Subagent reasoning level", "Subagent description", "Tool access", "Subagent prompt", "Save", "Cancel"} {
				rect, ok := tt.Find(app.t(key))
				if !ok || rect.W <= 0 || rect.H <= 0 || rect.X < 20 ||
					rect.X+rect.W > float32(test.width) || rect.Y < 38 || rect.Y+rect.H > 1000 {
					t.Fatalf("%s is missing or clipped: %+v", key, rect)
				}
				bounds[key] = rect
			}
			name, chosen, reasoning := bounds["Subagent name"], bounds["Subagent model"], bounds["Subagent reasoning level"]
			aligned := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1 }
			if test.width == 1320 && (!aligned(name.Y, chosen.Y) || !aligned(chosen.Y, reasoning.Y) || name.X >= chosen.X || chosen.X >= reasoning.X) {
				t.Fatalf("identity/model/reasoning are not aligned in the wide top row: %+v", bounds)
			}
			if bounds["Subagent description"].Y <= chosen.Y || bounds["Subagent prompt"].Y <= bounds["Tool access"].Y {
				t.Fatal("description/tools/prompt order does not follow the form hierarchy")
			}
			for _, label := range []string{"Tool access", "Custom tools"} {
				if err := tt.Click(app.t(label)); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			messageTool, found := tt.Find(app.t("Available tools") + " send_message")
			if !found || messageTool.W < 160 {
				t.Fatalf("send_message label needs room before the next checkbox: %+v", messageTool)
			}
			for _, name := range []string{"grep", "glob", "skill"} {
				label := app.t("Available tools") + " " + name
				rect, ok := tt.Find(label)
				if !ok || rect.W <= 0 || rect.H <= 0 || rect.X < 0 || rect.X+rect.W > float32(test.width) || rect.Y < 0 || rect.Y+rect.H > 1000 {
					t.Fatalf("%s clipped: %+v", name, rect)
				}
				t.Logf("%s bounds: %+v", name, rect)
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if slices.Contains(app.runtimeUI.subagent.Tools, name) {
					t.Fatalf("%s still enabled", name)
				}
			}
			if directory := os.Getenv("GCODE_CUSTOM_SUBAGENT_EVIDENCE"); directory != "" {
				writeCustomSubagentImage(t, tt, directory, test.name+"-form")
				app.runtimeUI.subagentVisibility().Set(false)
				tt.Frame()
				writeCustomSubagentImage(t, tt, directory, test.name+"-list")
			}
		})
	}
}

func writeCustomSubagentImage(t *testing.T, tt *ui.Tester, directory, name string) {
	t.Helper()
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(directory, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(file, tt.Image())
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("write custom subagent render: %v %v", err, closeErr)
	}
}
