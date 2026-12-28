package desktop

import (
	"fmt"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/host"
	"gcode/internal/memory"
	"gcode/internal/model"
	"gcode/internal/storage"
	"github.com/egoist/mygo/ui"
)

func clickMemoryControl(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestMemoryPageScopedEditsAndRemoval(t *testing.T) {
	core := desktopCore(t)
	for range 2 {
		desktopExecute(t, core, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Name: "Atlas", Path: t.TempDir()}})
	}
	desktopExecute(t, core, contracts.EditMemory{Action: contracts.SaveMemory, Content: "Global preference"})
	a, _ := settingsAppForCore(t, core)
	project := a.state.Projects[0]
	a.memoryUI.refreshPage()
	a.OpenRoute("settings/Memory")
	tt := ui.NewTester(a.View, 1180, 860)
	defer tt.Close()
	click := func(label string) { t.Helper(); clickMemoryControl(t, tt, label) }
	click("Add memory")
	click("Memory scope")
	click("Atlas (" + project.Path + ")")
	click("Memory content")
	tt.Type("Prefer small patches")
	click("Save")
	entries := desktopSnapshot(t, core).Memory.Entries
	if len(entries) != 2 || entries[0].ProjectID != project.ID || entries[0].Content != "Prefer small patches" {
		t.Fatal("new memory did not persist in the selected project")
	}
	if tt.HasText("Global preference") || !tt.HasText(entries[0].Content) {
		t.Fatal("add did not reveal the target scope")
	}
	click("Edit memory")
	click("Memory content")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Prefer focused tests")
	click("Save")
	edited := desktopSnapshot(t, core).Memory.Entries
	if len(edited) != 2 || edited[0].ID != entries[0].ID || edited[0].ProjectID != entries[0].ProjectID || edited[0].Content != "Prefer focused tests" {
		t.Fatal("editing did not preserve the entry identity and scope")
	}
	click("Memory scope")
	click("All memories")
	if !tt.HasText(edited[0].Content) || !tt.HasText("Global preference") {
		t.Fatal("all memories did not include both scopes")
	}
	click("Search memories")
	tt.Type("  FOCUSED ")
	tt.Frame()
	if !tt.HasText(edited[0].Content) || tt.HasText("Global preference") {
		t.Fatal("search did not narrow the visible entries")
	}
	if clear, ok := tt.AccessByRole(ui.RoleButton, "Clear all memories"); !ok || !clear.Disabled {
		t.Fatal("bulk deletion must be unavailable while search results hide memories")
	}
	click("Delete memory")
	click("Cancel")
	if len(desktopSnapshot(t, core).Memory.Entries) != 2 {
		t.Fatal("cancel deleted a memory")
	}
	click("Delete memory")
	holdDelete(t, tt, "Confirm delete")
	if got := desktopSnapshot(t, core).Memory.Entries; len(got) != 1 || got[0] != entries[1] || !tt.HasText("No matching memories") {
		t.Fatal("single deletion affected another scope or discarded the search")
	}
}

func TestMemoryPageSwitchesAndScopedClear(t *testing.T) {
	core := desktopCore(t)
	desktopExecute(t, core, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Name: "Atlas", Path: t.TempDir()}})
	projectID := desktopSnapshot(t, core).Projects[0].ID
	desktopExecute(t, core, contracts.EditMemory{Action: contracts.SaveMemory, Content: "Keep the original names"})
	desktopExecute(t, core, contracts.EditMemory{Action: contracts.SaveMemory, ProjectID: projectID, Content: "Use the test directory"})
	a, _ := settingsAppForCore(t, core)
	a.OpenRoute("settings/Memory")
	tt := ui.NewTester(a.View, 1100, 840)
	defer tt.Close()
	click := func(label string) { t.Helper(); clickMemoryControl(t, tt, label) }
	before := desktopSnapshot(t, core).Memory
	click("Enable automatic memory capture")
	if got := desktopSnapshot(t, core).Memory; got.AutoCapture == before.AutoCapture || !got.Enabled {
		t.Fatal("automatic preference toggle changed the wrong option")
	}
	click("Enable memory")
	if got := desktopSnapshot(t, core).Memory; got.Enabled || len(got.Entries) != 2 {
		t.Fatal("turning memory off must keep saved entries")
	}
	for _, name := range []string{"Edit memory", "Add memory", "Enable automatic memory capture"} {
		if control, ok := tt.AccessNamed(name); !ok || !control.Disabled {
			t.Fatalf("%s still available with memory turned off", name)
		}
	}
	click("Memory scope")
	click("Global")
	click("Clear global memories")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got := desktopSnapshot(t, core).Memory; len(got.Entries) != 2 {
		t.Fatal("Escape did not cancel clearing")
	}
	click("Clear global memories")
	holdDelete(t, tt, "Confirm delete")
	if got := desktopSnapshot(t, core).Memory.Entries; len(got) != 1 || got[0].ProjectID != projectID || !tt.HasText("No saved memories") {
		t.Fatal("global clear affected a project")
	}
	click("Enable memory")
	click("Memory scope")
	click("Atlas")
	click("Clear project memories")
	holdDelete(t, tt, "Confirm delete")
	if got := desktopSnapshot(t, core).Memory; !got.Enabled || len(got.Entries) != 0 {
		t.Fatal("project clear failed")
	}
}

func TestMemoryPageProtectsDraftAndStaleConfirmation(t *testing.T) {
	a, core := settingsTestApp(t)
	a.OpenRoute("settings/Memory")
	tt := ui.NewTester(a.View, 1100, 860)
	defer tt.Close()
	click := func(label string) { t.Helper(); clickMemoryControl(t, tt, label) }
	click("Add memory")
	if item, ok := tt.AccessByRole(ui.RoleButton, "Save"); !ok || !item.Disabled {
		t.Fatal("an empty memory could be submitted")
	}
	click("Memory content")
	tt.Type(strings.Repeat("文", contracts.MaxMemoryRunes))
	tt.Frame()
	if item, ok := tt.AccessByRole(ui.RoleButton, "Save"); !ok || item.Disabled {
		t.Fatal("the editor counted bytes instead of characters")
	}
	tt.Type("字")
	tt.Frame()
	if item, ok := tt.AccessByRole(ui.RoleButton, "Save"); !ok || !item.Disabled {
		t.Fatal("oversized content could be submitted")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Two lines\nare not a single fact")
	click("Save")
	if field, ok := tt.AccessNamed("Memory content"); !ok || !strings.Contains(field.Value, "Two lines") || len(desktopSnapshot(t, core).Memory.Entries) != 0 {
		t.Fatal("a rejected memory must leave the draft open and the host unchanged")
	}
	a.memoryUI.busy.Set(true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Add memory"); !ok {
		t.Fatal("Escape dismissed a pending mutation")
	}
	a.memoryUI.busy.Set(false)
	click("Cancel")
	click("Add memory")
	if field, ok := tt.AccessNamed("Memory content"); !ok || field.Value != "" {
		t.Fatal("a dismissed draft leaked into another editor")
	}
	click("Memory content")
	tt.Type("Prefer brief answers")
	click("Save")
	click("Memory scope")
	click("All memories")
	click("Clear all memories")
	desktopExecute(t, core, contracts.EditMemory{Action: contracts.SaveMemory, Content: "Another preference"})
	a.apply(desktopSnapshot(t, core))
	tt.Frame()
	holdDelete(t, tt, "Confirm delete")
	if len(desktopSnapshot(t, core).Memory.Entries) != 2 || !tt.HasText("The memories have changed. Close this dialog and review the latest entries.") {
		t.Fatal("a stale confirmation could delete memories added after the dialog opened")
	}
	click("Cancel")
	click("Clear all memories")
	holdDelete(t, tt, "Confirm delete")
	if got := desktopSnapshot(t, core).Memory; len(got.Entries) != 0 || !tt.HasText("No saved memories") {
		t.Fatal("clear all did not refresh the list")
	}
}

func TestMemoryPageSourceAfterReopen(t *testing.T) {
	core := desktopCore(t)
	desktopExecute(t, core, contracts.CreateSession{Name: "Source conversation"})
	state := desktopSnapshot(t, core)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	dir := state.Runtime.ConfigDirectory
	service, err := memory.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := service.Capture(state.Sessions[0], model.Message{Role: "user", UserInput: true, SourceText: "Remember I prefer short answers"})
	if err != nil || !changed {
		t.Fatalf("capture did not persist the source: %v", err)
	}
	store, err := storage.Open(storage.Options{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	reopened, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	a, _ := settingsAppForCore(t, reopened)
	a.OpenRoute("settings/Memory")
	tt := ui.NewTester(a.View, 1080, 800)
	defer tt.Close()
	if !tt.HasText("I prefer short answers") || !tt.HasText("Requested by you") {
		t.Fatal("a captured entry did not show its content and origin")
	}
	clickMemoryControl(t, tt, "Open source conversation")
	if a.route != "chat" || a.sessionID != state.Sessions[0].ID {
		t.Fatal("the origin did not open the original conversation")
	}
}

func TestMemoryPageSearchBeyondFirstBatchAndRevoke(t *testing.T) {
	core := desktopCore(t)
	for i := range 25 {
		desktopExecute(t, core, contracts.EditMemory{Action: contracts.SaveMemory, Content: fmt.Sprintf("Preference number %02d", i)})
	}
	a, _ := settingsAppForCore(t, core)
	a.OpenRoute("settings/Memory")
	tt := ui.NewTester(a.View, 1040, 820)
	defer tt.Close()
	if !tt.HasText("Show more") || tt.HasText("Preference number 00") {
		t.Fatal("expected a bounded first batch")
	}
	tt.Resize(1040, 2400)
	tt.Frame()
	clickMemoryControl(t, tt, "Show more")
	if !tt.HasText("Preference number 00") || tt.HasText("Show more") {
		t.Fatal("loading the remaining memories did not finish the list")
	}
	tt.Resize(1040, 820)
	a.memoryUI.refreshPage()
	tt.Frame()
	clickMemoryControl(t, tt, "Search memories")
	tt.Type("number 00")
	tt.Frame()
	if !tt.HasText("Preference number 00") || tt.HasText("Show more") {
		t.Fatal("search failed to find a memory beyond the first batch")
	}
	clickMemoryControl(t, tt, "Edit memory")
	a.state.Memory.Restricted = true
	a.memoryUI.refreshPage()
	tt.Frame()
	if _, open := tt.AccessNamed("Memory content"); open || tt.HasText("Preference number 00") || tt.HasText("Add memory") {
		t.Fatal("revoking access did not dismiss the editor and hide all memories")
	}
}

func TestMemoryPageRemovedProjectAllowsCleanupOnly(t *testing.T) {
	core := desktopCore(t)
	desktopExecute(t, core, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Name: "Atlas", Path: t.TempDir()}})
	projectID := desktopSnapshot(t, core).Projects[0].ID
	desktopExecute(t, core, contracts.EditMemory{Action: contracts.SaveMemory, Content: "Global preference"})
	desktopExecute(t, core, contracts.EditMemory{Action: contracts.SaveMemory, ProjectID: projectID, Content: "Old project preference"})
	desktopExecute(t, core, contracts.DeleteProject{ID: projectID})
	a, _ := settingsAppForCore(t, core)
	a.OpenRoute("settings/Memory")
	tt := ui.NewTester(a.View, 1100, 860)
	defer tt.Close()
	clickMemoryControl(t, tt, "Memory scope")
	clickMemoryControl(t, tt, "Project "+projectID)
	if !tt.HasText("Old project preference") || tt.HasText("Global preference") {
		t.Fatal("removed project was not kept separate from global memory")
	}
	for _, name := range []string{"Add memory", "Edit memory"} {
		if control, ok := tt.AccessNamed(name); !ok || !control.Disabled {
			t.Fatalf("%s still available for a removed project", name)
		}
	}
	clickMemoryControl(t, tt, "Clear project memories")
	holdDelete(t, tt, "Confirm delete")
	if entries := desktopSnapshot(t, core).Memory.Entries; len(entries) != 1 || entries[0].ProjectID != "" {
		t.Fatal("cleanup did not preserve global memory")
	}
}

func TestMemoryPageLayout(t *testing.T) {
	for _, tc := range []struct {
		name, language string
		width, size    float32
		dark           bool
	}{
		{"narrow-dark", "zh-CN", 380, 18, true},
		{"narrow-light", "en", 420, 20, false},
		{"wide-dark", "en", 1100, design.UIFontSize, true},
		{"wide-light", "zh-CN", 1100, design.UIFontSize, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := desktopCore(t)
			content := strings.Repeat("优先核对本地项目和测试结果。", 12)
			desktopExecute(t, core, contracts.EditMemory{Action: contracts.SaveMemory, Content: content})
			a, _ := settingsAppForCore(t, core)
			a.state.Settings.General.Language = tc.language
			a.palette = design.Palette("gcode", tc.dark)
			a.OpenRoute("settings/Memory")
			tt := ui.NewTester(func() {
				theme := a.palette.UI()
				theme.FontSize = tc.size
				ui.Current().SetTheme(theme)
				a.settingsView()
			}, tc.width, 940)
			defer tt.Close()
			tt.SetLocale(tc.language)
			tt.Frame()
			captureFrostEvidence(t, tt, "memory-list-"+tc.name)
			if tc.language == "zh-CN" && (!tt.HasText("记忆") || !tt.HasText("跨对话使用记忆") || !tt.HasText("添加记忆")) {
				t.Fatal("memory settings were not localized")
			}
			if !tt.HasText(content) || !tt.HasText(a.t("Memory")) {
				t.Fatal("missing heading or unmodified business content")
			}
			for _, name := range []string{"Enable memory", "Memory scope", "Search memories", "Add memory", "Edit memory", "Delete memory"} {
				r, ok := tt.Find(a.t(name))
				if !ok || r.W <= 0 || r.X < 0 || r.X+r.W > tc.width+1 {
					t.Fatalf("%s escaped the settings page: %+v", name, r)
				}
			}
			clickMemoryControl(t, tt, a.t("Edit memory"))
			tt.Advance(2 * designsystem.DialogEnterDuration)
			captureFrostEvidence(t, tt, "memory-edit-"+tc.name)
			panel, ok := tt.AccessByRole(ui.RoleDialog, a.t("Edit memory"))
			if !ok || panel.Bounds.X < 19 || panel.Bounds.X+panel.Bounds.W > tc.width-19 {
				t.Fatalf("dialog outside viewport: %+v", panel.Bounds)
			}
			for _, name := range []string{"Cancel", "Save"} {
				button, found := tt.AccessByRole(ui.RoleButton, a.t(name))
				if !found || button.Bounds.H <= 0 || button.Bounds.Y+button.Bounds.H > panel.Bounds.Y+panel.Bounds.H {
					t.Fatalf("%s not visible in editor: %+v", name, button.Bounds)
				}
			}
		})
	}
}
