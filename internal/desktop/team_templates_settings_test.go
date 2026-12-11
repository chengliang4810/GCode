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
		Instructions: "## Release checklist\n\nReview the changelog first.",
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

	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.teamSettings()
	}, 900, 900)
	tt.Frame()
	for _, label := range []string{
		"Release review", "Team details", "Conversation agent", "Team coordinator", "Reviewer", "Inspect release risks", "Verifier", "No role specified",
	} {
		if !tt.HasText(label) {
			t.Fatalf("global template card is missing %q: %v", label, tt.Texts())
		}
	}
	lead, hasLead := tt.Find("Conversation agent")
	member, hasMember := tt.Find("Reviewer")
	if !hasLead || !hasMember || lead.Y > member.Y || (lead.Y == member.Y && lead.X >= member.X) {
		t.Fatalf("expected the conversation agent before the members: lead=%+v member=%+v", lead, member)
	}
	if tt.HasText("Project only") || tt.HasText("Open file") || tt.HasText("Remove") {
		t.Fatalf("settings page exposed project or mutation controls: %v", tt.Texts())
	}
	if err := tt.Click("Team details Release review"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"Review the release", "Subagent: general-purpose", "Release checklist", "Review the changelog first."} {
		if !tt.HasText(label) {
			t.Fatalf("team details are missing %q: %v", label, tt.Texts())
		}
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
			app.palette = design.Palette("gcode-light", dark)
			app.route, app.section = "settings", "Subagents"
			app.teamTemplatesUI.loadedKey = "global|"
			app.draft = "Keep this draft"
			sessionID := app.sessionID
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				if app.route == "settings" {
					app.teamSettings()
				}
			}, 300, 550)
			if err := tt.Click("Create team"); err != nil {
				t.Fatal(err)
			}
			if app.route != "chat" || app.sessionID != sessionID || !app.focusComposer {
				t.Fatalf("expected to focus the existing composer, got route %q, session %q", app.route, app.sessionID)
			}
			parts := contracts.ParsePrompt(app.draft)
			if len(parts) != 2 || parts[0].Reference == nil || parts[0].Reference.ID != "team-creator" ||
				!strings.Contains(parts[1].Text, "any project") || !strings.HasSuffix(parts[1].Text, "Keep this draft") {
				t.Fatalf("unexpected composer draft: %q", app.draft)
			}
			savedDraft := app.draft
			app.route = "settings"
			tt.Frame()
			if err := tt.Click("Create team"); err != nil {
				t.Fatal(err)
			}
			if app.draft != savedDraft {
				t.Fatalf("reopening duplicated the request: %q", app.draft)
			}
		})
	}
}
