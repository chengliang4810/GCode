package desktop

import (
	"context"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestTeamTemplateSettingsCRUDThroughCore(t *testing.T) {
	app, core := runtimeSettingsTestApp(t)
	app.teamTemplatesUI.scope, app.teamTemplatesUI.projectID = "global", ""
	app.requestTeamTemplateList(true)
	if app.teamTemplatesUI.loading {
		t.Fatal("template list remained busy after synchronous command")
	}

	app.editTeamTemplate(nil)
	app.teamTemplatesUI.draft.Name = "Release review"
	app.teamTemplatesUI.draft.Description = "Review the release"
	app.teamTemplatesUI.draft.Instructions = "Inspect changes and report risks."
	app.saveTeamTemplateSettings()

	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var saved contracts.TeamTemplate
	for _, template := range snapshot.TeamTemplates {
		if template.Name == "Release review" {
			saved = template
			break
		}
	}
	if saved.ID == "" || saved.Scope != "global" || saved.Instructions == "" {
		t.Fatalf("template was not saved through the core: %+v", snapshot.TeamTemplates)
	}
	app.apply(snapshot)

	page := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(app.palette.UI())
		app.teamTemplateSettings(c)
	}, 900, 1000)
	page.Frame()
	if !page.HasText("Release review") || !page.HasText("All projects") {
		t.Fatalf("saved template is not visible in settings: %v", page.Texts())
	}

	clone := contracts.CloneTeamTemplate(saved)
	app.teamTemplatesUI.pendingDelete = &clone
	app.confirmSettingsRemoval("team-template", saved.ID, saved.Name)
	removal := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(app.palette.UI())
		app.settingsRemovalDialog(c)
	}, 900, 500)
	if err := removal.Click("Confirm delete"); err != nil {
		t.Fatal(err)
	}
	snapshot, err = core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, template := range snapshot.TeamTemplates {
		if template.ID == saved.ID {
			t.Fatalf("template was not deleted: %+v", snapshot.TeamTemplates)
		}
	}
}

func TestTeamTaskDetailsAndHostRestartReason(t *testing.T) {
	app := testApp(t, "default")
	app.state.Settings.General.Language = "en"
	app.state.TeamRuns = []contracts.TeamRun{{
		ID: "team-details", SessionID: "chat-0", Name: "Release team", Status: "paused", Reason: "host-restarted",
		Members: []contracts.TeamMember{{ID: "member-a", Name: "Builder", Status: "idle"}},
		Tasks: []contracts.TeamTask{
			{ID: "task-a", Title: "Inspect changes", Status: "completed", OwnerID: "member-a", Result: "No regressions found."},
			{ID: "task-b", Title: "Publish release", Status: "pending", DependsOn: []string{"task-a"}},
		},
	}}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(app.palette.UI())
		app.teamWorkspaceView(c, "team-details")
	}, 900, 900)
	tt.Frame()
	for _, text := range []string{"Builder", "Inspect changes", "No regressions found.", "Publish release", "Depends on: Inspect changes", "Host restarted; team is ready to continue"} {
		if !tt.HasText(text) {
			t.Fatalf("team detail missing %q: %v", text, tt.Texts())
		}
	}
	if tt.HasText("Review team result") {
		t.Fatal("host restart was incorrectly rendered as a result review")
	}
}
