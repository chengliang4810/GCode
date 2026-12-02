package desktop

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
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

func TestTeamTemplateSettingsDraftsGlobalRequest(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark-%t", dark), func(t *testing.T) {
			app := testApp(t, "default")
			app.palette = design.Palette("rcode-light", dark)
			app.route, app.section = "settings", "Team templates"
			app.teamTemplatesUI.loadedKey = "global|"
			app.draft = "Keep this draft"
			sessionID := app.sessionID
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(app.palette.UI())
				if app.route == "settings" {
					app.teamTemplateSettings(c)
				}
			}, 300, 550)
			if err := tt.Click("Draft template request"); err != nil {
				t.Fatal(err)
			}
			if app.route != "chat" || app.sessionID != sessionID || !app.focusComposer {
				t.Fatalf("expected to focus the existing composer, got route %q, session %q", app.route, app.sessionID)
			}
			parts := contracts.ParsePrompt(app.draft)
			if len(parts) != 2 || parts[0].Reference == nil || parts[0].Reference.ID != "team-creator" ||
				!strings.Contains(parts[1].Text, "global team template") || !strings.HasSuffix(parts[1].Text, "Keep this draft") {
				t.Fatalf("unexpected composer draft: %q", app.draft)
			}
			savedDraft := app.draft
			app.route = "settings"
			tt.Frame()
			if err := tt.Click("Draft template request"); err != nil {
				t.Fatal(err)
			}
			if app.draft != savedDraft {
				t.Fatalf("reopening duplicated the request: %q", app.draft)
			}
		})
	}
}
