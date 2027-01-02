package desktop

import (
	"errors"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	"github.com/egoist/mygo/ui"
)

func assertSavingDialog(t *testing.T, tt *ui.Tester, visible *ui.Signal[bool]) {
	t.Helper()
	tt.Frame()
	for _, label := range []string{"Close dialog", "Cancel"} {
		button, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || !button.Disabled {
			t.Fatalf("%s active during save: %+v", label, button)
		}
		tt.ClickAt(button.Bounds.Center())
		if !visible.Peek() {
			t.Fatalf("%s dismissed pending dialog", label)
		}
	}
	tt.Key(0, ui.KeyEscape)
	if !visible.Peek() {
		t.Fatal("Escape dismissed pending dialog")
	}
	tt.ClickAt(ui.Point{X: 4, Y: 4})
	if !visible.Peek() {
		t.Fatal("backdrop dismissed pending dialog")
	}
}

func TestSettingsTransactionDialogRetainsFocusedDraft(t *testing.T) {
	for _, name := range []string{"board", "goal", "queue", "automation"} {
		t.Run(name, func(t *testing.T) {
			app, _ := settingsTestApp(t)
			var draw, open func()
			var visible *ui.Signal[bool]
			var pending func(bool, string)
			var field string
			var read func() string
			switch name {
			case "board":
				state := &app.boardUI
				draw, field = app.boardPage, "Board name"
				open = func() { app.newBoard(); visible = state.open }
				pending = func(b bool, message string) { state.busy.Set(b); state.failure.Set(message) }
				read = func() string { return state.draft.Board.Name }
			case "goal":
				state := app.goalEditor("current")
				draw, field = func() { app.goalEditorView("current") }, "Goal objective"
				open = func() { app.openGoalEditor("current"); visible = state.open }
				pending = func(b bool, message string) {
					app.goalActions = map[string]bool{"current": b}
					app.publishTranscriptUpdates()
					state.failure.Set(message)
				}
				read = func() string { return state.draft }
			case "queue":
				state := &app.queueEditor
				draw, field = app.queueEditorDialog, "Message"
				open = func() {
					app.editQueueRow(contracts.QueuedMessage{ID: "queued", SessionID: "current"})
					visible = state.open
				}
				pending = func(b bool, message string) { state.busy.Set(b); state.failure.Set(message) }
				read = func() string { return state.draft.Peek() }
			case "automation":
				state := &app.automationUI
				draw, field = func() { app.automationPage(func() float32 { return 900 }) }, "Automation name"
				open = func() { app.editAutomation(nil); visible = state.visible }
				pending = func(b bool, message string) {
					state.Busy, state.Error = b, message
					state.refreshAction()
				}
				read = func() string { return state.Draft.Name }
			}
			tt := ui.NewTester(func() { ui.Current().SetTheme(app.palette.UI()); draw() }, 900, 600)
			open()
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			if err := clickAccessible(tt, ui.RoleTextField, field); err != nil {
				t.Fatal(err)
			}
			tt.Type("Draft")
			pending(true, "")
			assertSavingDialog(t, tt, visible)
			pending(false, "Save failed")
			tt.Frame()
			if !tt.HasText("Save failed") || read() != "Draft" || !tt.Focused(field) {
				t.Fatalf("failure lost editor state: draft=%q focus=%v text=%v", read(), tt.Focused(field), tt.Texts())
			}
			tt.Type(" again")
			if read() != "Draft again" {
				t.Fatal("could not continue editing after failure")
			}
			tt.Key(0, ui.KeyEscape)
			if visible.Peek() {
				t.Fatal("idle editor cannot be dismissed")
			}
		})
	}
}

func TestSettingsTransactionQueueRejectsRemovedRowWithoutLosingEdits(t *testing.T) {
	app, _ := settingsTestApp(t)
	holdDesktopJobs(t, app)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		app.queueEditorDialog()
	}, 680, 520)
	app.editQueueRow(contracts.QueuedMessage{ID: "removed", SessionID: "current", Text: "old"})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("new text")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	state := &app.queueEditor
	if len(app.jobs) != 1 || !state.busy.Peek() {
		t.Fatal("queue edit was not dispatched")
	}
	job := <-app.jobs
	assertSavingDialog(t, tt, state.open)
	_, err, readErr := app.runJob(job)
	if err == nil || readErr != nil {
		t.Fatalf("expected missing row, got %v / %v", err, readErr)
	}
	app.finishDispatchedCommand(job, err)
	tt.Frame()
	if !state.open.Peek() || state.draft.Peek() != "new text" || state.failure.Peek() == "" || !tt.Focused("Message") {
		t.Fatalf("queue rejection lost draft: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyS)
	if len(app.jobs) != 1 || !state.busy.Peek() {
		t.Fatal("failed edit could not be retried")
	}
}

func TestFileSubagentRefreshOnlyCompletesCurrentScope(t *testing.T) {
	app, _ := settingsTestApp(t)
	holdDesktopJobs(t, app)
	state := &app.fileSubagentsUI
	for _, session := range []string{"a", "b", "a"} {
		app.sessionID = session
		app.requestFileSubagents()
	}
	if len(app.jobs) != 3 {
		t.Fatal("missing scoped refresh")
	}
	for range 2 {
		app.finishDispatchedCommand(<-app.jobs, contracts.ErrSettingsChanged)
		if state.loading == nil || state.loadErr != "" {
			t.Fatal("a prior scope settled the active refresh")
		}
	}
	app.finishDispatchedCommand(<-app.jobs, nil)
	if state.loading != nil || state.loadErr != "" || state.sessionID != "a" {
		t.Fatal("active refresh did not finish")
	}
}

func TestFileSubagentSaveOwnsDraftAndSource(t *testing.T) {
	app, core := settingsTestApp(t)
	provider := model.Provider{ID: "p", Name: "Reviews", Protocol: model.Chat, BaseURL: "https://example.test/v1",
		Models: []model.Model{{ID: "model", ReasoningLevels: []string{"low", "high"}}}}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	global := contracts.SubagentProfile{ID: "reviewer", Name: "Global", Description: "Check", Source: contracts.SubagentProfileSourceGlobal,
		Model: &contracts.ModelSelection{ModelID: "p/model"}, ModelSet: true, ModelSource: contracts.SubagentModelSourceSettings}
	project := contracts.SubagentProfile{ID: global.ID, Name: "Project", Description: "Check", Source: contracts.SubagentProfileSourceProject}
	settings := app.state.Settings
	settings.Subagents = []contracts.SubagentProfile{global}
	app.dispatch(contracts.UpdateSettings{Settings: &settings})
	app.palette = design.Palette("gcode-light", false)
	state := &app.fileSubagentsUI
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		app.fileSubagentModelButton(project)
		app.fileSubagentModelDialog()
	}, 900, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
	}
	click("Edit model Project")
	click("Subagent model")
	click("Choose Inherit conversation model")
	holdDesktopJobs(t, app)
	click("Save")
	if len(app.jobs) != 1 || state.pendingID == "" {
		t.Fatal("file agent save did not start")
	}
	first := <-app.jobs
	assertSavingDialog(t, tt, state.visible)
	app.editFileSubagent(global)
	picker, ok := tt.AccessNamed("Subagent model")
	if !ok || !picker.Disabled || state.profile.Source != project.Source {
		t.Fatalf("saving editor allowed a model/profile change: %+v", picker)
	}
	tt.ClickAt(picker.Bounds.Center())
	if _, ok := tt.Find("Choose Use file default"); ok {
		t.Fatal("model picker opened during save")
	}
	app.saveFileSubagentModel()
	if len(app.jobs) != 0 {
		t.Fatal("double save enqueued a second command")
	}
	external := desktopSnapshot(t, core).Settings
	external.FilesWidth++
	desktopExecute(t, core, contracts.UpdateSettings{Settings: &external})
	snapshot, err, readErr := app.runJob(first)
	if !errors.Is(err, contracts.ErrSettingsChanged) || readErr != nil {
		t.Fatalf("expected real version conflict, got %v / %v", err, readErr)
	}
	app.finishDispatchedCommand(first, err)
	app.apply(snapshot)
	tt.Frame()
	if !state.visible.Peek() || state.pendingID != "" || state.error == "" || state.modelID != contracts.SubagentInheritModel {
		t.Fatal("failed save lost the inherited selection")
	}
	captureFrostEvidence(t, tt, "file-subagent-conflict")
	click("Save")
	if len(app.jobs) != 1 {
		t.Fatal("retry unavailable")
	}
	retry := <-app.jobs
	app.finishDispatchedCommand(first, nil)
	if !state.visible.Peek() || state.pendingID == "" {
		t.Fatal("an obsolete receipt closed the retry")
	}
	snapshot, err, readErr = app.runJob(retry)
	if err != nil || readErr != nil {
		t.Fatalf("retry: %v / %v", err, readErr)
	}
	app.apply(snapshot)
	app.finishDispatchedCommand(retry, nil)
	tt.Frame()
	saved := desktopSnapshot(t, core).Settings.Subagents
	if state.visible.Peek() || len(saved) != 2 || saved[0].Source != global.Source || saved[0].Model == nil ||
		*saved[0].Model != *global.Model || saved[1].Source != project.Source || !saved[1].ModelSet || saved[1].Model != nil {
		t.Fatalf("wrong scope saved: %+v", saved)
	}
	app.editFileSubagent(global)
	tt.Frame()
	app.finishDispatchedCommand(first, err)
	app.finishDispatchedCommand(retry, nil)
	if !state.visible.Peek() || state.error != "" || state.modelID != "p/model" {
		t.Fatal("a previous editor's receipt changed the current draft")
	}
	click("Cancel")
	app.editFileSubagent(saved[1])
	tt.Frame()
	click("Subagent model")
	click("Choose Use file default")
	app.jobs = nil
	click("Save")
	saved = desktopSnapshot(t, core).Settings.Subagents
	if len(saved) != 1 || saved[0].Source != global.Source || saved[0].Model == nil || *saved[0].Model != *global.Model {
		t.Fatalf("restoring the file default changed the global override: %+v", saved)
	}
}
