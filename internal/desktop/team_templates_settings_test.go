package desktop

import (
	"context"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestTeamTemplateSettingsShowsGlobalTemplatesReadOnly(t *testing.T) {
	app, core := runtimeSettingsTestApp(t)
	template := contracts.TeamTemplate{
		ID: "release-review", Name: "Release review", Description: "Review the release", Scope: "global",
		Members: []contracts.TeamMemberDefinition{
			{Name: "Reviewer", Role: "Inspect release risks", ProfileID: "general-purpose"},
			{Name: "Verifier", ProfileID: "general-purpose"},
		},
	}
	if err := core.Execute(context.Background(), contracts.Command{Kind: "team.template.save", Team: &contracts.TeamCommand{
		Scope: "global", Template: &template, Action: "save",
	}}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	app.apply(snapshot)
	app.state.TeamTemplates = append(app.state.TeamTemplates, contracts.TeamTemplate{ID: "project-only", Name: "Project only", ProjectID: "project-1", Scope: "project"})

	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(app.palette.UI())
		app.teamTemplateSettings(c)
	}, 900, 900)
	tt.Frame()
	for _, label := range []string{
		"Release review", "Open file", "2 members", "Reviewer", "Inspect release risks", "Verifier", "No role specified",
	} {
		if !tt.HasText(label) {
			t.Fatalf("global template card is missing %q: %v", label, tt.Texts())
		}
	}
	if tt.HasText("Project only") || tt.HasText("New template") || tt.HasText("Remove") {
		t.Fatalf("settings page exposed project or mutation controls: %v", tt.Texts())
	}
}

func TestTeamTemplateSettingsListIsGlobalOnly(t *testing.T) {
	app := testApp(t, "default")
	app.state.TeamTemplates = []contracts.TeamTemplate{
		{ID: "global", Name: "Global", Scope: "global"},
		{ID: "project", Name: "Project", ProjectID: "project-1", Scope: "project"},
	}
	got := app.globalTeamTemplates()
	if len(got) != 1 || got[0].ID != "global" {
		t.Fatalf("unexpected global template projection: %+v", got)
	}
}
