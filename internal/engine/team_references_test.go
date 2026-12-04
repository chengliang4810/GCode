package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestTeamReferenceUsesCurrentWorktreeTemplateAndTaskText(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	projectRoot, worktree := t.TempDir(), t.TempDir()
	projectID := "team-reference-project"
	if err := os.MkdirAll(filepath.Join(worktree, ".agents", teamTemplateDirectory), 0700); err != nil {
		t.Fatal(err)
	}
	template := []byte("---\nid: review\nname: Worktree review\nmembers:\n  - name: builder\n    role: implementation\n    profile: general-purpose\n---\nUse the worktree files.\n")
	if err := os.WriteFile(filepath.Join(worktree, ".agents", teamTemplateDirectory, "review.md"), template, 0600); err != nil {
		t.Fatal(err)
	}

	core.mu.Lock()
	core.state.Projects = append(core.state.Projects, contracts.Project{ID: projectID, Path: projectRoot})
	leader := newTestSession(t, core, projectID, "Team reference")
	leader.CWD = worktree
	core.state.Sessions[core.sessionIndex(leader.ID)] = leader
	ref := contracts.PromptReference{Kind: "team", ID: "review", Label: "Worktree review"}
	messageID := "message-user"
	if err := core.createReferencedTeamLocked(leader, ref, messageID, teamTaskText(ref.Markdown()+" fix the failing tests")); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	team := core.state.TeamRuns[len(core.state.TeamRuns)-1]
	core.mu.Unlock()

	if team.Template.ID != "review" || team.Template.Name != "Worktree review" || team.MessageID != messageID ||
		team.Goal != "fix the failing tests" || len(team.Members) != 1 || team.Members[0].Name != "builder" {
		t.Fatalf("saved team reference was not bound to the current worktree: %+v", team)
	}
	if len(team.Messages) != 0 {
		t.Fatalf("model-style referenced team unexpectedly received a synthetic kickoff: %+v", team.Messages)
	}
}

func TestTeamReferenceRejectsMultipleTeamsAndPreservesOrdinaryTeamIntent(t *testing.T) {
	first := contracts.PromptReference{Kind: "team", ID: "first", Label: "First"}
	second := contracts.PromptReference{Kind: "team", ID: "second", Label: "Second"}
	if _, err := teamReferenceInPrompt(first.Markdown() + " " + second.Markdown()); err == nil {
		t.Fatal("multiple saved team references were accepted")
	}
	if ref, err := teamReferenceInPrompt("Please create an agent team for this task"); err != nil || ref != nil {
		t.Fatalf("ordinary team intent was mistaken for a saved team reference: ref=%v err=%v", ref, err)
	}
	if got := teamTaskText("Fix tests with " + first.Markdown()); got != "Fix tests with" {
		t.Fatalf("team reference was not removed from the durable goal: %q", got)
	}
}

func TestMessageSendTeamReferenceRollsBackWhenLeaderAlreadyHasTeam(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()

	core.mu.Lock()
	leader := newTestSession(t, core, "", "Existing team")
	core.state.TeamRuns = []contracts.TeamRun{{ID: "existing-team", SessionID: leader.ID, Status: teamStatusActive}}
	messageCount := len(core.state.Messages[leader.ID])
	historyCount := len(core.history[leader.ID])
	contextCount := len(core.context[leader.ID])
	core.mu.Unlock()

	ref := (contracts.PromptReference{Kind: "team", ID: "review", Label: "Review team"}).Markdown()
	err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{
		SessionID: leader.ID, Text: ref + " Do not replace the existing team.", RequestID: "team-reference-existing",
	}})
	if err == nil || !strings.Contains(err.Error(), "unfinished team") {
		t.Fatalf("sending with an unfinished team returned %v", err)
	}

	core.mu.Lock()
	defer core.mu.Unlock()
	if len(core.state.TeamRuns) != 1 || core.state.TeamRuns[0].ID != "existing-team" {
		t.Fatalf("failed reference send changed team state: %+v", core.state.TeamRuns)
	}
	if len(core.state.Messages[leader.ID]) != messageCount || len(core.history[leader.ID]) != historyCount || len(core.context[leader.ID]) != contextCount {
		t.Fatalf("failed reference send leaked an unaccepted message: messages=%d/%d history=%d/%d context=%d/%d",
			len(core.state.Messages[leader.ID]), messageCount, len(core.history[leader.ID]), historyCount, len(core.context[leader.ID]), contextCount)
	}
}

func TestMessageSendTeamReferenceStartsExistingTemplateTeam(t *testing.T) {
	var core *Engine
	var sawTeamPrompt atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		encoded, _ := json.Marshal(body)
		if strings.Contains(string(encoded), "Team \\\"Review team\\\"") && strings.Contains(string(encoded), "team-") &&
			strings.Contains(string(encoded), "Review the requested change.") {
			sawTeamPrompt.Store(true)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		subagentText(w, model.Chat, "Started with the saved team.")
	}))
	defer provider.Close()
	core = openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "team-reference", Name: "Team reference fixture", Protocol: model.Chat, BaseURL: provider.URL,
		Models: []model.Model{{ID: "test"}},
	}}}); err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Reference project"}}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	templateDir := filepath.Join(workspace, ".agents", teamTemplateDirectory)
	if err := os.MkdirAll(templateDir, 0700); err != nil {
		t.Fatal(err)
	}
	writePluginFile(t, workspace, ".agents/agents/file-builder.md",
		"---\nname: file-builder\ndescription: Build a fix\nomitClaudeMd: true\nskills: [go-review]\n---\nImplement the requested fix.\n")
	if err := os.WriteFile(filepath.Join(templateDir, "review.md"), []byte("---\nid: review\nname: Review team\nmembers:\n  - name: builder\n    role: implementation\n    profile: file-builder\n---\nReview the requested change.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ref := (contracts.PromptReference{Kind: "team", ID: "review", Label: "Review team"}).Markdown()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{
		ProjectID: state.Projects[0].ID, ModelID: "team-reference/test", Text: ref + " Fix the failing tests.", RequestID: "team-reference-send",
	}}); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, func(snapshot contracts.Snapshot) bool {
		return len(snapshot.TeamRuns) == 1 && len(snapshot.Runs) == 1 && snapshot.Runs[0].Status != contracts.RunStatusRunning
	})
	team := state.TeamRuns[0]
	if team.Template.ID != "review" || team.Name != "Review team" || team.Goal != "Fix the failing tests." || team.Status != teamStatusActive {
		t.Fatalf("saved team reference did not start the expected team: %+v", team)
	}
	if len(team.Members) != 1 || team.Members[0].Profile.ID != "file-builder" || !team.Members[0].Profile.SkipProjectInstructions {
		t.Fatalf("team member did not inherit omitClaudeMd from its file agent: %+v", team.Members)
	}
	if !slices.Equal(team.Members[0].Profile.Skills, []string{"go-review"}) {
		t.Fatalf("team member did not inherit skills from its file agent: %+v", team.Members[0].Profile)
	}
	if !sawTeamPrompt.Load() {
		t.Fatal("lead model did not receive the selected team context")
	}
}
