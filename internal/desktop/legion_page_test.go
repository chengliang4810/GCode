package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	"github.com/egoist/mygo/ui"
)

func legionTester(t *testing.T, app *App, width, height float32) *ui.Tester {
	t.Helper()
	app.route = "legion"
	app.legionUI.refreshPage()
	tt := ui.NewTester(func() {
		theme := app.palette.UI()
		if app.state.Settings.Appearance.FontSize > 0 {
			theme.FontSize = float32(app.state.Settings.Appearance.FontSize)
		}
		ui.Current().SetTheme(theme)
		app.legionPage()
		app.toastView()
	}, width, height)
	t.Cleanup(tt.Close)
	tt.Frame()
	return tt
}

func clickLegion(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%v, texts %v", err, tt.Texts())
	}
	tt.Advance(200 * time.Millisecond)
}

func TestLegionSquadEditor(t *testing.T) {
	app, core := settingsTestApp(t)
	desktopExecute(t, core, contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Editor project"},
	})
	app.apply(desktopSnapshot(t, core))
	tt := legionTester(t, app, 1000, 1080)
	click := func(label string) { t.Helper(); clickLegion(t, tt, label) }
	click("New squad")
	click("Save")
	if !tt.HasText("Enter a squad name.") {
		t.Fatalf("empty name accepted: %v", tt.Texts())
	}
	click("Squad name")
	tt.Type("Release")
	click("Light squad")
	if tt.HasText("Add engineer") || len(app.legionUI.draft.Members) != 3 {
		t.Fatal("light template did not restrict engineering to one member")
	}
	click("Assault squad")
	if !tt.HasText("Charlie") || len(app.legionUI.draft.Members) != 5 {
		t.Fatal("assault template missing third engineer")
	}
	click("Standard squad")
	click("Configure Alpha")
	click("Member name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Kernel")
	click("Project-relative path")
	tt.Type("internal")
	click("Member instructions")
	tt.Type("Preserve existing ")
	app.legionUI.refreshPage()
	tt.Frame()
	tt.Type("APIs")
	if got := app.legionUI.draft.Members[2].Instructions; got != "Preserve existing APIs" {
		t.Fatalf("page refresh lost focus or member edits: %q, %v", got, tt.Texts())
	}
	click("Light squad")
	click("Standard squad")
	if !tt.HasText("Kernel") {
		t.Fatal("switching back to the template discarded member edits")
	}
	click("Add engineer")
	if len(app.legionUI.draft.Members) != 6 {
		t.Fatal("engineer not added")
	}
	click("Configure Engineer 3")
	click("Standing orders")
	tt.Type("Keep the worktree")
	click("Acceptance criteria")
	tt.Type("Run package tests")
	click("Save")
	squads := desktopSnapshot(t, core).Legion.Squads
	if len(squads) != 1 || squads[0].Name != "Release" || squads[0].Template != contracts.LegionStandard ||
		squads[0].Orders != "Keep the worktree" || squads[0].Objectives != "Run package tests" ||
		squads[0].ProjectID != app.state.Projects[0].ID || len(squads[0].Members) != 6 {
		t.Fatalf("squad not saved: %+v, view %v", squads, tt.Texts())
	}
	m := squads[0].Members[2]
	if m.ID == "" || m.Name != "Kernel" || m.Area != "internal" || m.Instructions != "Preserve existing APIs" {
		t.Fatalf("edited member not persisted: %+v", m)
	}
	click("Edit squad")
	click("Remove member")
	if len(app.legionUI.draft.Members) != 5 || !slices.Equal(app.state.Legion.Squads[0].Members, squads[0].Members) {
		t.Fatal("draft mutated the live projection")
	}
	app.legionUI.busy.Set(true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !app.legionUI.dialog.Peek() {
		t.Fatal("escape discarded a pending edit")
	}
	app.legionUI.busy.Set(false)
	click("Save")
	if saved := desktopSnapshot(t, core).Legion.Squads[0]; len(saved.Members) != 5 || saved.Members[1].ID != m.ID {
		t.Fatalf("member removal lost identity: %+v", saved)
	}
	click("Delete squad")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if len(desktopSnapshot(t, core).Legion.Squads) != 1 || app.legionUI.dialog.Peek() {
		t.Fatal("escape should cancel the delete")
	}
	click("Delete squad")
	holdDelete(t, tt, "Confirm delete")
	if !tt.HasText("No squads") || len(desktopSnapshot(t, core).Legion.Squads) != 0 {
		t.Fatal("delete did not persist")
	}
}

func TestLegionDeploymentFailureRetryAndStop(t *testing.T) {
	app, core := settingsTestApp(t)
	desktopExecute(t, core, contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Offline project"},
	})
	id := desktopSnapshot(t, core).Projects[0].ID
	desktopExecute(t, core, contracts.EditLegion{
		Action: contracts.LegionCreateSquad, ProjectID: id, Name: "Offline team", Template: contracts.LegionLight,
	})
	app.apply(desktopSnapshot(t, core))
	tt := legionTester(t, app, 900, 740)
	click := func(label string) { t.Helper(); clickLegion(t, tt, label) }
	click("Deploy")
	click("Deploy")
	if !tt.HasText("Describe the task for the squad.") {
		t.Fatal("empty task did not keep deployment dialog open")
	}
	click("Operation task")
	tt.Type("Check release steps")
	click("Deploy")
	// No model provider is configured in this isolated host.
	for jobs := 1; jobs <= 2; jobs++ {
		snapshot := awaitDesktopSnapshot(t, core, "", func(s contracts.Snapshot) bool {
			ops := s.Legion.Operations
			return len(ops) == 1 && len(ops[0].Jobs) == jobs && ops[0].Stage == contracts.LegionFailed
		})
		app.apply(snapshot)
		tt.Frame()
		if !tt.HasText("Check release steps") || !tt.HasText("Retry") || tt.HasText("Deploy") ||
			tt.HasText("Accept") || tt.HasText("Edit squad") || snapshot.Legion.Operations[0].Error == "" {
			t.Fatalf("invalid failure actions: %v", tt.Texts())
		}
		if jobs == 1 {
			click("Retry")
		}
	}
	click("Stop operation")
	click("Confirm stop")
	if !tt.HasText("Deploy") {
		t.Fatalf("stopped squad did not become available: %v", tt.Texts())
	}
	click("Delete squad")
	holdDelete(t, tt, "Confirm delete")
	click("History")
	if !tt.HasText("Check release steps") || !tt.HasText("Stopped") || tt.HasText("Retry") {
		t.Fatalf("deleted squad history was lost: %v", tt.Texts())
	}
}

func TestLegionMemberProjectChoices(t *testing.T) {
	app, core := settingsTestApp(t)
	for _, name := range []string{"First project", "Second project"} {
		desktopExecute(t, core, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: name}})
	}
	project := desktopSnapshot(t, core).Projects[1]
	dir := filepath.Join(project.Path, ".gcode")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	provider := model.Provider{
		ID: "local", Name: "Project team", Protocol: model.Chat, BaseURL: "http://127.0.0.1:1",
		Models: []model.Model{{ID: "strong", ReasoningLevels: []string{"low", "high"}}, {ID: "plain"}},
	}
	data, err := json.Marshal([]model.Provider{provider})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	desktopExecute(t, core, contracts.RefreshModelCatalog{ProjectID: project.ID})
	app.apply(desktopSnapshot(t, core))
	tt := legionTester(t, app, 980, 920)
	click := func(label string) { t.Helper(); clickLegion(t, tt, label) }
	click("New squad")
	click("Squad name")
	tt.Type("Package team")
	click("Project")
	click(project.Name + " (" + project.Path + ")")
	click("Configure Alpha")
	click("Agent")
	if tt.HasExactText("Plan") || tt.HasExactText("Explore") {
		t.Fatal("read-only agent offered to the engineer")
	}
	click("General purpose")
	click("Model")
	click("Project team/strong")
	click("Reasoning effort")
	click("High")
	click("Model")
	click("Project team/plain")
	if tt.HasText("Reasoning effort") || app.legionUI.draft.Members[2].Reasoning != "" {
		t.Fatal("model change kept an unsupported reasoning level")
	}
	click("Model")
	click("Project team/strong")
	click("Reasoning effort")
	click("High")
	click("Save")
	squads := desktopSnapshot(t, core).Legion.Squads
	if len(squads) != 1 || squads[0].ProjectID != project.ID || squads[0].Members[2].ModelID != "local/strong" ||
		squads[0].Members[2].Reasoning != "high" {
		t.Fatalf("scoped model not saved: %+v, view %v", squads, tt.Texts())
	}
	click("Edit squad")
	click("Configure Alpha")
	if !tt.HasExactText("High") {
		t.Fatalf("stored effort did not match selector choice: %v", tt.Texts())
	}
	click("Assault squad")
	if got := app.legionUI.draft.Members[1]; got.ID != squads[0].Members[2].ID || got.ModelID != "local/strong" {
		t.Fatalf("template change lost the existing engineer: %+v", got)
	}
	click("Cancel")
}

func TestLegionResponsiveWorkspace(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []float32{360, 620, 1080} {
			t.Run(fmt.Sprintf("dark=%t/width=%.0f", dark, width), func(t *testing.T) {
				app, core := settingsTestApp(t)
				theme := "gcode-light"
				if dark {
					theme = "gcode-dark"
				}
				app.palette = design.Palette(theme, dark)
				desktopExecute(t, core, contracts.CreateProject{
					ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Desktop project"},
				})
				id := desktopSnapshot(t, core).Projects[0].ID
				for _, title := range []string{"Delivery team", "Archive team"} {
					desktopExecute(t, core, contracts.EditLegion{
						Action: contracts.LegionCreateSquad, ProjectID: id, Name: title, Template: contracts.LegionStandard,
						Objectives: strings.Repeat("测试通过 verify results. ", 22),
					})
				}
				app.apply(desktopSnapshot(t, core))
				if width == 360 {
					app.state.Settings.Appearance.FontSize = 20
				}
				tt := legionTester(t, app, width, 760)
				captureFrostEvidence(t, tt, fmt.Sprintf("legion_qa_workspace_%t_%.0f", dark, width))
				list, ok := tt.Find("Delivery team")
				deploy, found := tt.Find("Deploy")
				if !ok || !found || deploy.X < 0 || deploy.X+deploy.W > width || deploy.Y+deploy.H > 760 {
					t.Fatalf("unreachable actions, list %+v deploy %+v, %v", list, deploy, tt.Texts())
				}
				if width < 740 && deploy.Y < list.Y+list.H || width >= 740 && deploy.X < list.X+list.W {
					t.Fatalf("list and detail overlap, list %+v deploy %+v", list, deploy)
				}
				clickLegion(t, tt, "Archive team")
				if app.legionUI.squadID != app.state.Legion.Squads[1].ID {
					t.Fatal("list selection did not reach details")
				}
				clickLegion(t, tt, "Edit squad")
				captureFrostEvidence(t, tt, fmt.Sprintf("legion_qa_editor_%t_%.0f", dark, width))
				for _, label := range []string{"Squad name", "Save", "Cancel", "Assault squad"} {
					box, ok := tt.Find(label)
					if !ok || box.X < 0 || box.X+box.W > width+1 || box.Y+box.H > 760 {
						t.Fatalf("dialog field %q outside viewport: %+v, %v", label, box, tt.Texts())
					}
				}
				clickLegion(t, tt, "Cancel")
				if app.legionUI.dialog.Peek() || app.legionUI.squadID != app.state.Legion.Squads[1].ID {
					t.Fatal("closing the editor lost list context")
				}
			})
		}
	}
}
