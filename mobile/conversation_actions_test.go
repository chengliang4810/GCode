package main

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TestMobileQueueShowsHumanActionsAndKeepsDrafts(t *testing.T) {
	for _, shape := range []struct {
		name  string
		width int
		dark  bool
	}{
		{name: "narrow-light", width: 320},
		{name: "wide-dark", width: 920, dark: true},
	} {
		t.Run(shape.name, func(t *testing.T) {
			a := conversationActionApp(t)
			a.link.mirror.state.Queue = []contracts.QueuedMessage{
				{ID: "q1", SessionID: "s1", Text: "First\nqueued message"},
				{ID: "q2", SessionID: "s1", Source: "hook", Text: "Hidden hook result"},
				{ID: "q3", SessionID: "s1", Delivery: "steer", Text: "Already steering"},
				{ID: "q4", SessionID: "other", Text: "Different conversation"},
			}
			a.link.mirror.state.Runs = []contracts.Run{{ID: "r1", SessionID: "s1", Status: contracts.RunStatusRunning}}
			a.conversationNavigation("s1").draft = "Separate draft"
			tt := ui.NewTesterWith(func(c *ui.Context) {
				k := a.phoneTokens(c)
				a.conversationQueue(c, k, conversationStatusOf(a.link.mirror.state, "s1"))
				a.conversationActionSheet(c, k)
			}, shape.width, 520, ui.TesterOptions{Dark: shape.dark})
			tt.Frame()
			for _, label := range []string{"1 queued", "First queued message"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			for _, label := range []string{"Send now (interrupt)", "Send as steering", "Edit queued message", "Remove queued message"} {
				if _, found := tt.AccessByRole(ui.RoleButton, label); !found {
					t.Errorf("missing usable queue action %q, visible: %v", label, tt.Texts())
				}
			}
			writeConversationActionShot(t, tt, "queued-actions-"+shape.name)
			if err := tt.Click("Edit queued message"); err != nil {
				t.Fatal(err)
			}
			if button, found := tt.AccessByRole(ui.RoleButton, i18n.MoveToComposer); !found || !button.Disabled {
				t.Fatalf("editor can overwrite another draft: %+v", button)
			}
			a.conversationNavigation("s1").draft = ""
			tt.Frame()
			if button, found := tt.AccessByRole(ui.RoleButton, i18n.MoveToComposer); !found || button.Disabled {
				t.Fatalf("editor cannot move the message to an available composer: %+v", button)
			}
			writeConversationActionShot(t, tt, "queued-editor-"+shape.name)
		})
	}
}

func TestMobileQueueEditTransferWaitsForAcceptance(t *testing.T) {
	a := conversationActionApp(t)
	row := contracts.QueuedMessage{ID: "q1", Attachments: []contracts.Attachment{{ID: "a1", Name: "details.txt"}}}
	view := &conversationNavigation{}
	panel := &chatActionSheet{open: true, busy: true, kind: chatQueueEdit, text: "Edited message"}
	state := &chatActionState{movingDrafts: map[*conversationNavigation]bool{view: true}}
	a.settleQueueAction(state, panel, row, view, errors.New("queue action rejected"))
	if !panel.open || panel.busy || panel.notice == "" || panel.text != "Edited message" || view.draft != "" {
		t.Fatalf("rejected removal lost the editor or modified the draft: %+v, draft %q", panel, view.draft)
	}
	panel.busy = true
	a.settleQueueAction(state, panel, row, view, nil)
	if panel.open || panel.busy || view.draft != "Edited message" || len(view.attachments) != 1 || view.attachments[0].ID != "a1" {
		t.Fatalf("accepted removal did not move text and attachments: %+v, %+v", panel, view)
	}
	view.attachments[0].Name = "renamed"
	if row.Attachments[0].Name != "details.txt" {
		t.Fatal("draft mutates the remote row's attachments")
	}
}

func TestMobileRetryTargetsLatestEligibleRun(t *testing.T) {
	for _, tc := range []struct {
		name         string
		latestStatus string
		subagent     string
		want         string
	}{
		{name: "failed", latestStatus: contracts.RunStatusFailed, want: "latest"},
		{name: "interrupted", latestStatus: contracts.RunStatusInterrupted, want: "latest"},
		{name: "succeeded after failure", latestStatus: contracts.RunStatusCompleted},
		{name: "working", latestStatus: contracts.RunStatusRunning},
		{name: "stopping", latestStatus: contracts.RunStatusStopping},
		{name: "failed child", latestStatus: contracts.RunStatusFailed, subagent: "Explorer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := contracts.Snapshot{
				Sessions: []contracts.Session{{ID: "s1", SubagentType: tc.subagent}},
				Runs: []contracts.Run{
					{ID: "latest", SessionID: "s1", Status: tc.latestStatus, StartedAt: time.Unix(3, 0)},
					{ID: "old", SessionID: "s1", Status: contracts.RunStatusFailed, StartedAt: time.Unix(2, 0)},
					{ID: "other", SessionID: "s2", Status: contracts.RunStatusFailed, StartedAt: time.Unix(4, 0)},
				},
			}
			if got := retryableRunID(state, "s1"); got != tc.want {
				t.Fatalf("retry run = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMobileChildConversationIsReachableAndReadOnly(t *testing.T) {
	a := conversationActionApp(t)
	a.link.mirror.state.Sessions = append(a.link.mirror.state.Sessions,
		contracts.Session{ID: "s2", ParentSessionID: "s1", SubagentType: "Explorer", Title: "Read the sources"},
		contracts.Session{ID: "side", ParentSessionID: "s1", SideChat: true, Title: "Side chat"},
		contracts.Session{ID: "flow", ParentSessionID: "s1", SubagentType: contracts.SubagentWorkflow, Title: "Workflow"},
	)
	a.conversationNavigation("s1").draft = "Parent draft"
	tt := ui.NewTester(func(c *ui.Context) {
		k := a.phoneTokens(c)
		a.conversationRecovery(c, k)
		if a.childConversationFooter(c, k) {
			barIcon(c.Key("test-back"), k, "alt-arrow-left", "Back", false, a.backFromConversation)
		}
		a.conversationActionSheet(c, k)
	}, 360, 600)
	tt.Frame()
	if err := tt.Click("Agents"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Side chat") || tt.HasText("Workflow") {
		t.Fatalf("non-agent sessions leaked into Agents: %v", tt.Texts())
	}
	if err := tt.Click("Read the sources"); err != nil {
		t.Fatal(err)
	}
	if a.openSession != "s2" || !tt.HasText("Subagent conversations are read-only.") {
		t.Fatalf("child did not open read-only: session %q, texts %v", a.openSession, tt.Texts())
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	if a.openSession != "s1" || a.conversationNavigation("s1").draft != "Parent draft" {
		t.Fatalf("back did not restore the parent and its draft: session %q", a.openSession)
	}
}
