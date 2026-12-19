package desktop

import (
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSubagentSaveFailureStaysInFormAndRetries(t *testing.T) {
	for _, kind := range []string{"custom", "builtin"} {
		t.Run(kind, func(t *testing.T) {
			app, core := settingsTestApp(t)
			app.route, app.section = "settings", "Subagents"
			app.state.Settings.Appearance.FontSize = 20
			app.saveSettings()
			holdDesktopJobs(t, app)
			description := "Keep this " + kind + " draft"
			prompt := "Keep this " + kind + " prompt"
			if kind == "custom" {
				app.editSubagent(nil)
				app.runtimeUI.subagent.Name = "Retryable custom"
			} else {
				builtin := contracts.DefaultSubagentProfiles()[0]
				app.editSubagent(&builtin)
			}
			app.runtimeUI.subagent.Description = description
			app.runtimeUI.subagent.Prompt = prompt

			tt := ui.NewTester(app.View, 900, 600)
			if err := tt.Click("Save"); err != nil {
				t.Fatal(err)
			}
			finishQueued[contracts.UpdateSettings](t, app, errors.New("settings unavailable"))
			app.jobs = nil
			app.apply(desktopSnapshot(t, app.service))
			tt.Frame()

			tt.Frame()
			if app.state.Settings.Appearance.FontSize != 20 {
				t.Fatal("settings rollback changed the audit font size")
			}
			if !app.runtimeUI.subagentVisibility().Peek() || app.runtimeUI.subagentError != "settings unavailable" || app.errorText != "" {
				t.Fatalf("failed save escaped the editor: open=%v inline=%q global=%q", app.runtimeUI.subagentVisibility().Peek(), app.runtimeUI.subagentError, app.errorText)
			}
			if alert, ok := tt.AccessByRole(ui.RoleAlert, "settings unavailable"); !ok || alert.Bounds.W <= 0 || alert.Bounds.H <= 0 {
				t.Fatalf("failed save has no bounded inline alert: %+v, %v", alert, ok)
			}
			if save, ok := tt.AccessByRole(ui.RoleButton, "Save"); !ok || save.Disabled {
				t.Fatalf("failed save did not leave an enabled retry action: %+v, %v", save, ok)
			}
			if app.settingsPending != 0 || app.desiredSettings != nil {
				t.Fatalf("failed save did not settle settings authority: pending=%d desired=%v", app.settingsPending, app.desiredSettings != nil)
			}
			if kind == "custom" && app.runtimeUI.subagent.Name != "Retryable custom" {
				t.Fatalf("failed save discarded the draft name: %+v", app.runtimeUI.subagent)
			}
			if app.runtimeUI.subagent.Description != description || app.runtimeUI.subagent.Prompt != prompt {
				t.Fatalf("failed save discarded the draft: %+v", app.runtimeUI.subagent)
			}
			captureFixedSubagentFrame(t, tt, app, kind, "failure")

			app.service = core
			if err := tt.Click("Save"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if app.runtimeUI.subagentVisibility().Peek() || app.runtimeUI.subagentError != "" || app.errorText != "" {
				t.Fatalf("retry did not close the editor cleanly: open=%v inline=%q global=%q", app.runtimeUI.subagentVisibility().Peek(), app.runtimeUI.subagentError, app.errorText)
			}
			snapshot, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if kind == "custom" {
				if !slices.ContainsFunc(snapshot.Settings.Subagents, func(profile contracts.SubagentProfile) bool {
					return profile.Name == "Retryable custom" && profile.Description == description && profile.Prompt == prompt
				}) {
					t.Fatalf("successful custom retry was not persisted: %+v", snapshot.Settings.Subagents)
				}
			} else if !slices.ContainsFunc(snapshot.Settings.Subagents, func(profile contracts.SubagentProfile) bool {
				return profile.ID == app.runtimeUI.subagent.ID && profile.Description == description && profile.Prompt == prompt
			}) {
				t.Fatalf("successful built-in retry was not persisted: %+v", snapshot.Settings.Subagents)
			}
			captureFixedSubagentFrame(t, tt, app, kind, "retry-success")
		})
	}
}

func TestLateSubagentSaveFailureAfterSectionChangeStaysLocal(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.route, app.section = "settings", "Subagents"
	app.editSubagent(nil)
	profileID := app.runtimeUI.subagent.ID
	app.runtimeUI.subagent.Name = "Late result"
	app.runtimeUI.subagentPendingID = "subagent-save-late"
	app.runtimeUI.subagentPendingProfile = profileID
	app.runtimeUI.subagentCloseAfterSave = true

	authoritative := copySettings(app.authoritativeSettings)
	desired := copySettings(authoritative)
	desired.Subagents = append(desired.Subagents, app.runtimeUI.subagent)
	app.state.Settings = desired
	app.desiredSettings = &desired
	app.settingsPending = 1
	app.selectSettingsSection("General")
	if app.runtimeUI.subagentPendingID != "subagent-save-late" {
		t.Fatal("section navigation discarded the request identity before its result arrived")
	}

	app.commandFinished(contracts.UpdateSettings{ID: "subagent-save-late", Settings: &desired}, errors.New("late settings failure"))
	if app.errorText != "" || app.runtimeUI.subagentPendingID != "" || app.settingsPending != 0 || app.desiredSettings != nil {
		t.Fatalf("late subagent failure escaped or left settings pending: global=%q pendingID=%q settingsPending=%d desired=%v", app.errorText, app.runtimeUI.subagentPendingID, app.settingsPending, app.desiredSettings != nil)
	}
	if slices.ContainsFunc(app.state.Settings.Subagents, func(profile contracts.SubagentProfile) bool { return profile.ID == profileID }) {
		t.Fatal("late failed profile remained in the authoritative settings projection")
	}
	app.editSubagent(nil)
	if app.runtimeUI.subagentError != "" || !app.runtimeUI.subagentVisibility().Peek() {
		t.Fatalf("reopening the editor did not clear the settled late error: open=%v error=%q", app.runtimeUI.subagentVisibility().Peek(), app.runtimeUI.subagentError)
	}
}

func TestSubagentListShowsFailedToggleWithoutAnEditor(t *testing.T) {
	app, core := settingsTestApp(t)
	app.route, app.section = "settings", "Subagents"
	profile := contracts.SubagentProfile{ID: "audit-agent", Name: "Audit agent", Description: "A temporary test profile"}
	settings := copySettings(app.state.Settings)
	settings.Subagents = append(settings.Subagents, profile)
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	app.apply(snapshot)
	holdDesktopJobs(t, app)
	tt := ui.NewTester(app.View, 900, 600)
	if err := tt.Click("Enable Audit agent"); err != nil {
		t.Fatal(err)
	}
	finishQueued[contracts.UpdateSettings](t, app, errors.New("settings unavailable"))
	app.jobs = nil
	app.apply(desktopSnapshot(t, app.service))
	tt.Frame()

	tt.Frame()
	if app.errorText != "" || app.runtimeUI.subagentVisibility().Peek() {
		t.Fatal("a failed list toggle interrupted the settings page")
	}
	if alert, ok := tt.AccessByRole(ui.RoleAlert, "settings unavailable"); !ok || alert.Bounds.H <= 0 {
		t.Fatal("a failed list toggle needs visible feedback even without an editor")
	}
	if setting, ok := tt.AccessByRole(ui.RoleSwitch, "Enable Audit agent"); !ok || !setting.Checked {
		t.Fatal("the switch did not restore the persisted configuration")
	}
}

func captureFixedSubagentFrame(t *testing.T, tt *ui.Tester, app *App, kind, phase string) {
	t.Helper()
	directory := os.Getenv("GCODE_SUBAGENT_FAILURE_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	name := "subagent-" + kind + "-" + phase + "-fixed-900x600-font20"
	file, err := os.Create(filepath.Join(directory, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, tt.Image()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	save, saveOK := tt.AccessByRole(ui.RoleButton, "Save")
	alert, alertOK := tt.AccessByRole(ui.RoleAlert, "settings unavailable")
	errorBounds, errorFound := tt.Find("settings unavailable")
	data, err := json.MarshalIndent(map[string]any{
		"kind":             kind,
		"phase":            phase + "-fixed",
		"renderer":         "MyGo ui.NewTester through App.View; not native-window or visual parity acceptance",
		"width":            900,
		"height":           600,
		"fontSize":         20,
		"formOpen":         app.runtimeUI.subagentVisibility().Peek(),
		"globalError":      app.errorText,
		"subagentError":    app.runtimeUI.subagentError,
		"accessibleAlert":  alertOK,
		"alertBounds":      alert,
		"errorTextVisible": tt.HasText("settings unavailable"),
		"errorBounds":      errorBounds,
		"errorFound":       errorFound,
		"saveFound":        saveOK,
		"saveDisabled":     save.Disabled,
		"draftName":        app.runtimeUI.subagent.Name,
		"draftDescription": app.runtimeUI.subagent.Description,
		"draftPrompt":      app.runtimeUI.subagent.Prompt,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, name+".json"), append(data, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
}
