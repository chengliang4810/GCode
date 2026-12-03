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

func TestTeamTranscriptCard(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	a.palette = design.Palette("gcode-light", false)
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

}

func TestTeamMemberStatusForRun(t *testing.T) {
	member := contracts.TeamMember{Status: "idle"}
	if got := teamMemberStatusForRun(contracts.TeamRun{Status: "finished"}, member); got != "Completed" {
		t.Fatalf("finished run member status=%q, want Completed", got)
	}
	if got := teamMemberStatusForRun(contracts.TeamRun{Status: "ended"}, member); got != "Stopped" {
		t.Fatalf("ended run member status=%q, want Stopped", got)
	}
	if got := teamMemberStatusForRun(contracts.TeamRun{Status: "active"}, member); got != "Pending" {
		t.Fatalf("active run member status=%q, want Pending", got)
	}
}

func TestTeamTaskProgress(t *testing.T) {
	completed, total := teamTaskProgress(contracts.TeamRun{Tasks: []contracts.TeamTask{
		{Status: "completed"}, {Status: "running"}, {Status: "done"},
	}})
	if completed != 2 || total != 3 {
		t.Fatalf("team task progress=%d/%d, want 2/3", completed, total)
	}
}

func TestTeamParticipantName(t *testing.T) {
	a := testApp(t, "default")
	run := contracts.TeamRun{SessionID: "lead-session", Members: []contracts.TeamMember{{ID: "member-1", SessionID: "member-session", Name: "Researcher"}}}
	for _, tc := range []struct {
		input, want string
	}{
		{"member-1", "Researcher"},
		{"member-session", "Researcher"},
		{"lead", "Team lead"},
		{"lead-session", "Team lead"},
		{"user", "User"},
		{"*", "All members"},
	} {
		if got := a.teamParticipantName(run, tc.input); got != tc.want {
			t.Fatalf("teamParticipantName(%q)=%q, want %q", tc.input, got, tc.want)
		}
	}
}
