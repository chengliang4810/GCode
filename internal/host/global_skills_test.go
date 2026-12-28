package host

import (
	"encoding/json"
	"gcode/internal/resources"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestResourceRefreshUsesFileMetadataAndRuntimeReadsSelectedSkill(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeResourceFile(t, project, ".git/HEAD", "ref: refs/heads/main\n")
	writeResourceFile(t, home, ".agents/skills/shared/SKILL.md", "---\nname: shared\ndescription: Global review\n---\nHOME_SKILL_BODY")
	writeResourceFile(t, project, ".gcode/skills/shared/SKILL.md", "---\nname: shared\ndescription: Project review\n---\nLOCAL_SKILL_BODY")
	writeResourceFile(t, project, ".gcode/skills/manual/SKILL.md", "---\nname: manual\ndescription: Manual only\ndisable-model-invocation: true\n---\nMANUAL_BODY")
	writeResourceFile(t, project, ".gcode/prompts/review.md", "---\ndescription: Review template\n---\nCompare $1 and $2")
	writeResourceFile(t, project, ".claude/commands/ignored.md", "IGNORED")
	core, root := resourceCore(t)
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(state.UserResources.Skills) != 1 || state.UserResources.Skills[0].Name != "shared" {
		t.Fatalf("global skill discovery %+v", state.UserResources.Skills)
	}
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: project}}); err != nil {
		t.Fatal(err)
	}
	state, err = core.Snapshot(t.Context())
	if err != nil || len(state.Projects) != 1 {
		t.Fatalf("resource project not created: %v %+v", err, state.Projects)
	}
	if err := core.RefreshResources(t.Context(), contracts.RefreshResources{Action: contracts.ListResources, ProjectID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	state, err = core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	public := state.UserResources
	if len(public.Skills) != 2 || len(public.Commands) != 1 || public.Commands[0].Name != "review" {
		t.Fatalf("workspace metadata %+v", public)
	}
	data, _ := json.Marshal(public)
	if strings.Contains(string(data), "_BODY") || strings.Contains(string(data), "Compare $1") || strings.Contains(string(data), "IGNORED") {
		t.Fatalf("unexpected public content %s", data)
	}
	runtime, err := resources.Prepare(root, core.storage.Directory(), project, "s", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, regular := runtime.Catalog.SkillLines("", true, 16000)
	text := strings.Join(regular, "\n")
	if !strings.Contains(text, "Project review") || strings.Contains(text, "Global review") || strings.Contains(text, "Manual only") || strings.Contains(text, "_BODY") {
		t.Fatalf("invalid skill metadata %s", text)
	}
	expanded, err := runtime.Catalog.Expand("/skill:manual source")
	if err != nil || !strings.Contains(expanded, "MANUAL_BODY") || !strings.HasSuffix(expanded, "source") {
		t.Fatalf("explicit skill: %v %s", err, expanded)
	}
	expanded, err = resources.ExpandPrompt(root, project, `/review "two words" next`)
	if err != nil || expanded != "Compare two words and next" {
		t.Fatalf("template: %v %s", err, expanded)
	}
	if err := os.Remove(filepath.Join(project, ".gcode", "skills", "shared", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	expanded, err = resources.ExpandPrompt(root, project, "/skill:shared")
	if err != nil || !strings.Contains(expanded, "HOME_SKILL_BODY") {
		t.Fatalf("fresh discovery after deletion: %s %v", expanded, err)
	}
}
