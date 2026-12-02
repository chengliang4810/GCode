package engine

import (
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
)

func TestTeamTemplatesDiscoverProjectOverrideAndSave(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	projectRoot := t.TempDir()
	projectID := "project-team-templates"
	core.mu.Lock()
	core.state.Projects = append(core.state.Projects, contracts.Project{ID: projectID, Path: projectRoot})
	core.mu.Unlock()

	globalRoot := filepath.Join(core.storage.ConfigDirectory(), teamTemplateDirectory)
	projectTemplateRoot := filepath.Join(projectRoot, ".agents", teamTemplateDirectory)
	if err := os.MkdirAll(globalRoot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(projectTemplateRoot, 0700); err != nil {
		t.Fatal(err)
	}
	global := []byte("---\nid: review\nname: Global review\nmembers:\n  - name: global\n    role: Review\n    profile: general-purpose\n---\nGlobal instructions\n")
	project := []byte("---\nid: review\nname: Project review\nmembers:\n  - name: project\n    role: Review\n    profile: general-purpose\n---\nProject instructions\n")
	if err := os.WriteFile(filepath.Join(globalRoot, "review.md"), global, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectTemplateRoot, "review.md"), project, 0600); err != nil {
		t.Fatal(err)
	}
	projectAgents := filepath.Join(projectRoot, ".agents", "agents")
	if err := os.MkdirAll(projectAgents, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectAgents, "file-review.md"), []byte("---\nname: file-review\ndescription: Project file reviewer\n---\nReview the project files.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	leader := newTestSession(t, core, projectID, "Template lead")
	profiles := core.teamProfilesLocked(leader.ID)
	core.mu.Unlock()
	if !containsSubagentProfile(profiles, "file-review") {
		t.Fatalf("project agent definition was not available to team creation: %+v", profiles)
	}

	core.mu.Lock()
	templates, err := core.discoverTeamTemplatesLocked(projectID, "", "")
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(templates) != 1 || templates[0].Scope != teamTemplateProjectScope || templates[0].Name != "Project review" ||
		len(templates[0].Members) != 1 || templates[0].Members[0].Name != "project" {
		t.Fatalf("project template did not override global template: %+v", templates)
	}

	saved := contracts.TeamTemplate{
		ID: "implementation", Name: "Implementation", Scope: teamTemplateProjectScope, ProjectID: projectID,
		Instructions: "Implement the assigned change.", Members: []contracts.TeamMemberDefinition{{Name: "builder", Role: "Build", ProfileID: "general-purpose"}},
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "team.template.save", Team: &contracts.TeamCommand{
		ProjectID: projectID, Scope: teamTemplateProjectScope, Template: &saved,
	}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(projectTemplateRoot, "implementation.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || string(data) == "Implement the assigned change." {
		t.Fatalf("saved template was not written as frontmatter markdown: %q", data)
	}
	globalSaved := contracts.TeamTemplate{ID: "global-save", Name: "Global save", Scope: teamTemplateGlobalScope}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "team.template.save", Team: &contracts.TeamCommand{
		ProjectID: projectID, Scope: teamTemplateGlobalScope, Template: &globalSaved,
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(globalRoot, "global-save.md")); err != nil {
		t.Fatalf("global template was written outside the global directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectTemplateRoot, "global-save.md")); !os.IsNotExist(err) {
		t.Fatalf("global template unexpectedly shadowed the project directory")
	}

	if err := core.Execute(t.Context(), contracts.Command{Kind: "team.template.list", Team: &contracts.TeamCommand{
		ProjectID: projectID, Scope: teamTemplateProjectScope,
	}}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.TeamTemplates) != 2 {
		t.Fatalf("saved project template was not discovered: %+v", snapshot.TeamTemplates)
	}

	worktree := t.TempDir()
	core.mu.Lock()
	core.state.Sessions[core.sessionIndex(leader.ID)].CWD = worktree
	core.markSessionDirtyLocked(leader.ID)
	err = core.persistLocked(leader.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	saved.ID = "worktree-only"
	if err := core.Execute(t.Context(), contracts.Command{Kind: "team.template.save", Team: &contracts.TeamCommand{
		ProjectID: projectID, SessionID: leader.ID, Scope: teamTemplateProjectScope, Template: &saved,
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(worktree, ".agents", teamTemplateDirectory, "worktree-only.md")); err != nil {
		t.Fatalf("template was not saved in the conversation's worktree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectTemplateRoot, "worktree-only.md")); !os.IsNotExist(err) {
		t.Fatalf("template unexpectedly changed the project checkout: %v", err)
	}

	for _, command := range []contracts.Command{
		{Kind: "team.template.list", Team: &contracts.TeamCommand{Scope: "global"}},
		{Kind: "team.template.choices", Team: &contracts.TeamCommand{ProjectID: projectID}},
		{Kind: "team.template.choices", Team: &contracts.TeamCommand{SessionID: leader.ID}},
	} {
		if err := core.Execute(t.Context(), command); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err = core.Snapshot(t.Context(), leader.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.TeamTemplates) != 2 || snapshot.TeamTemplates[1].Name != "Global review" {
		t.Fatalf("project lookup changed the global settings catalog: %+v", snapshot.TeamTemplates)
	}
	projectChoices := snapshot.TeamTemplateChoices[contracts.TeamTemplateChoiceScope("", projectID)]
	if len(projectChoices) != 3 || projectChoices[2].Name != "Project review" || len(projectChoices[2].Members) != 0 {
		t.Fatalf("unexpected project picker choices: %+v", projectChoices)
	}
	worktreeChoices := snapshot.TeamTemplateChoices[contracts.TeamTemplateChoiceScope(leader.ID, projectID)]
	if len(worktreeChoices) != 3 || worktreeChoices[1].Name != "Global review" || worktreeChoices[2].ID != "worktree-only" {
		t.Fatalf("unexpected worktree picker choices: %+v", worktreeChoices)
	}
}

func containsSubagentProfile(profiles []contracts.SubagentProfile, id string) bool {
	for _, profile := range profiles {
		if profile.ID == id {
			return true
		}
	}
	return false
}
