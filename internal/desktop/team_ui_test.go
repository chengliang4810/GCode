package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestTeamStatusLabels(t *testing.T) {
	for _, tc := range []struct {
		input, want string
	}{
		{"active", "Running"},
		{"paused", "Paused"},
		{"finished", "Finished"},
		{"ended", "Ended"},
		{"", "Pending"},
	} {
		if got := teamStatusLabel(tc.input); got != tc.want {
			t.Fatalf("teamStatusLabel(%q)=%q, want %q", tc.input, got, tc.want)
		}
	}
	if got := teamMemberStatus(contracts.TeamMember{Status: "blocked"}); got != "Blocked" {
		t.Fatalf("blocked member status=%q", got)
	}
	if teamMemberNeedsReview(contracts.TeamMember{Reason: "task is blocked"}) {
		t.Fatal("ordinary blocked reason became a review action")
	}
	if !teamMemberNeedsReview(contracts.TeamMember{Reason: "team task needs review: verify output"}) {
		t.Fatal("review reason did not become a review action")
	}
}

func TestTeamComposerPromptAndTranscriptCard(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	a.palette = design.Palette("rcode-light", false)
	message := contracts.Message{ID: "team-launch", SessionID: a.sessionID, Role: "user", Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: "delegate"}}}
	a.state.Messages[a.sessionID] = []contracts.Message{message}
	a.state.TeamRuns = []contracts.TeamRun{{
		ID: "team-1", SessionID: a.sessionID, MessageID: message.ID, Name: "Release team", Goal: "Ship the release",
		Status: "paused", Members: []contracts.TeamMember{{ID: "member-1", Name: "Researcher", Role: "research", Status: "running"}},
	}}
	a.state.TeamRuns = append(a.state.TeamRuns, contracts.TeamRun{ID: "team-2", SessionID: a.sessionID, MessageID: message.ID, Name: "QA team", Status: "active"})
	card := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(a.palette.UI())
		a.teamTranscriptCard(c, message)
	}, 720, 300)
	card.Frame()
	for _, text := range []string{"Release team", "QA team", "Ship the release", "Continue team", "Open team"} {
		if !card.HasText(text) {
			t.Fatalf("team card missing %q: %v", text, card.Texts())
		}
	}

	a.state.TeamRuns[0].Status = "ended"
	a.state.TeamRuns[1].Status = "ended"
	prompt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(a.palette.UI())
		a.teamComposerCard(c)
	}, 720, 120)
	prompt.Frame()
	if !prompt.HasText("Build another team") {
		t.Fatalf("ended team did not leave a new-team prompt: %v", prompt.Texts())
	}
}

func TestTeamTemplateProjectFiltering(t *testing.T) {
	a := testApp(t, "default")
	a.projectID = "project-1"
	a.state.TeamTemplates = []contracts.TeamTemplate{
		{ID: "global", Name: "Global"},
		{ID: "project", Name: "Project", ProjectID: "project-1"},
		{ID: "other", Name: "Other", ProjectID: "project-2"},
	}
	got := a.teamTemplatesForProject()
	if len(got) != 2 || got[0].ID != "global" || got[1].ID != "project" {
		t.Fatalf("unexpected project template filter: %+v", got)
	}
}
