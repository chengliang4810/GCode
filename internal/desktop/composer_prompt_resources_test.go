package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestComposerPromptDiscoversWorkspaceResourcesWithoutOpeningSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	write := func(root, name, body string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(home, ".agents/skills/check/SKILL.md", "---\nname: check\ndescription: Global\n---\nGlobal skill")
	core := desktopCore(t)
	for _, name := range []string{"alpha", "beta"} {
		project := filepath.Join(t.TempDir(), name)
		if output, err := exec.CommandContext(t.Context(), "git", "init", "--quiet", project).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, output)
		}
		write(project, ".gcode/skills/check/SKILL.md", "---\nname: check\ndescription: "+name+"\n---\nLocal skill")
		write(project, ".gcode/prompts/"+name+".md", "Run "+name+" $ARGUMENTS")
		desktopExecute(t, core, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: project}})
	}
	app, _ := settingsAppForCore(t, core)
	app.syncPromptResources()
	if len(app.state.Projects) != 2 {
		t.Fatal(app.state.Projects)
	}
	check := func(name string) {
		t.Helper()
		items := app.promptChoices("/", "skill:ch", "")
		if len(items) != 1 || items[0].ref.Kind != "skill" || items[0].ref.ID != "check" || items[0].description != name {
			t.Fatalf("wrong skill for %s: %+v", name, items)
		}
		commands := app.state.UserResources.Commands
		if name == "Global" && len(commands) != 0 || name != "Global" && (len(commands) != 1 || commands[0].Name != name) {
			t.Fatalf("wrong templates for %s: %+v", name, commands)
		}
	}
	first, second := app.state.Projects[0], app.state.Projects[1]
	check(filepath.Base(first.Path))
	revision := app.state.Revision
	app.syncPromptResources()
	if app.state.Revision != revision {
		t.Fatal("unchanged directory triggered another scan")
	}
	app.selectComposerProject(second)
	check(filepath.Base(second.Path))
	sends, stops := 0, 0
	tt := promptTester(t, app, 380, &sends, &stops)
	if err := tt.Click("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/skill:ch")
	if len(app.prompt.choices) != 1 || app.prompt.choices[0].description != filepath.Base(second.Path) {
		t.Fatalf("typed selection: %+v", app.prompt.choices)
	}
	app.clearComposerProject()
	tt.Frame()
	check("Global")
	if len(app.prompt.choices) != 1 || app.prompt.choices[0].description != "Global" {
		t.Fatalf("stale picker after leaving project: %+v", app.prompt.choices)
	}
	tt.Key(0, ui.KeyEnter)
	if sends != 0 || !strings.Contains(app.draft, "gcode://skill/check") || contracts.PlainPrompt(app.draft) != "/skill:check " {
		t.Fatalf("skill invocation: %q", app.draft)
	}
}
