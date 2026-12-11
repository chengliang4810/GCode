package desktop

import (
	"testing"
	"time"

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
	card := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		a.teamTranscriptCard(message)
	}, 720, 300)
	card.Frame()
	for _, text := range []string{"Release team", "QA team", "Ship the release", "Continue team", "Team chat"} {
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

func TestTeamChatGroupsBySenderRecipientAndLocalDate(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*60*60)
	first := contracts.TeamMessage{From: "worker", To: "*", At: time.Date(2026, 12, 4, 15, 58, 0, 0, time.UTC)}
	for _, tc := range []struct {
		name  string
		to    string
		delay time.Duration
		want  bool
	}{
		{"same conversation", "*", time.Minute, true},
		{"new local day", "*", 2 * time.Minute, false},
		{"new recipient", "user", time.Minute, false},
		{"older message", "*", -time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := contracts.TeamMessage{From: "worker", To: tc.to, At: first.At.Add(tc.delay)}
			if got := teamChatContinues(first, next, location); got != tc.want {
				t.Fatalf("grouped = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestTeamChatComposerAndTabsAtSidebarWidth(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := testApp(t, "default")
		a.palette = design.Palette("", dark)
		at := a.now()
		run := contracts.TeamRun{
			ID: "team-chat", Name: "Release review", Status: "active",
			Members: []contracts.TeamMember{{ID: "worker", Name: "Researcher"}, {ID: "designer", Name: "Designer"}},
			Tasks:   []contracts.TeamTask{{ID: "task", Title: "Check reconnect", Status: "running"}},
			Messages: []contracts.TeamMessage{
				{ID: "1", From: "worker", To: "*", Text: "Reconnect passed", At: at},
				{ID: "2", From: "user", To: "worker", Text: "Please check the case where the host restarts and the session draft needs to be restored.", At: at.Add(time.Minute)},
				{ID: "3", From: "worker", To: "user", Text: "I will check the restart", At: at.Add(2 * time.Minute)},
			},
		}
		a.state.TeamRuns = []contracts.TeamRun{run}
		const width, height = 360, 540
		view := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(a.palette.UI())
			a.teamWorkspaceView(run.ID)
		}, width, height)
		view.Frame()
		input, ok := view.Find("Write a message")
		if !ok || input.Y < height-100 || input.X+input.W > width {
			t.Fatalf("composer is not pinned within the sidebar: %+v", input)
		}
		incoming, ok := view.Find("Reconnect passed")
		if !ok {
			t.Fatal("incoming message missing")
		}
		outgoing, ok := view.Find("Please check the case where the host restarts and the session draft needs to be restored.")
		if !ok || outgoing.X <= incoming.X || outgoing.X+outgoing.W > width || outgoing.H < incoming.H*2 {
			t.Fatalf("outgoing message should align right and wrap: %+v, incoming %+v", outgoing, incoming)
		}
		draft := a.teamUI.draft(run)
		draft.messageDraft.Set("Keep this draft")
		if err := view.Click("All members"); err != nil {
			t.Fatal(err)
		}
		if err := view.ChooseMenuItem("Designer"); err != nil {
			t.Fatal(err)
		}
		if draft.directTo.Peek() != "designer" {
			t.Fatalf("selected recipient = %q, want designer", draft.directTo.Peek())
		}
		if err := view.Click("Tasks"); err != nil {
			t.Fatal(err)
		}
		if !view.HasText("Check reconnect") || view.HasText("Reconnect passed") {
			t.Fatalf("unexpected tasks view: %v", view.Texts())
		}
		if err := view.Click("Team chat"); err != nil {
			t.Fatal(err)
		}
		if draft.messageDraft.Peek() != "Keep this draft" || draft.directTo.Peek() != "designer" || !view.HasText("Only to you") {
			t.Fatalf("chat did not retain draft or recipient: %+v", draft)
		}
		name := "team-chat-light-sidebar"
		if dark {
			name = "team-chat-dark-sidebar"
		}
		captureFrostEvidence(t, view, name)
	}
}
