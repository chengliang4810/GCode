package desktop

import (
	"fmt"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestTeamWorkspaceOpensMemberEditor(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark-%t", dark), func(t *testing.T) {
			app := testApp(t, "default")
			app.palette = design.Palette("gcode-light", dark)
			app.teamTemplatesUI.loadedKey = "global||"
			app.state.TeamTemplates = []contracts.TeamTemplate{
				{ID: "release-review", Name: "Release review", Scope: "global", Members: []contracts.TeamMemberDefinition{
					{Name: "Reviewer", Role: "Review release risks", Avatar: "🔎", Prompt: "Inspect the release"},
				}},
				{ID: "private", Name: "Project only", Scope: "project", ProjectID: "project-1"},
			}
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(app.palette.UI())
				app.teamSettings()
			}, 380, 600)
			if (!tt.HasText("🔎") || !tt.HasText("Reviewer")) || tt.HasText("Project only") {
				t.Fatalf("unexpected global team list: %v", tt.Texts())
			}
			if err := tt.Click("Edit Release review"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !app.teamTemplatesUI.editing.Peek() || !tt.HasText("Member prompt") {
				t.Fatalf("editor did not open: %v", tt.Texts())
			}
			app.teamTemplatesUI.draft.Members[0].Name = "New name"
			if app.state.TeamTemplates[0].Members[0].Name != "Reviewer" {
				t.Fatal("editing changed the saved roster before saving")
			}
		})
	}
}
