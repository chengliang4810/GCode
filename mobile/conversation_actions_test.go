package main

import (
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"

	"github.com/egoist/mygo/ui"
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
				{ID: "q5", SessionID: "s1", Text: "Second task"},
				{ID: "q2", SessionID: "s1", Source: "hook", Text: "Hidden hook result"},
				{ID: "q3", SessionID: "s1", Delivery: "steer", Text: "Already steering"},
				{ID: "q4", SessionID: "other", Text: "Different conversation"},
			}
			a.link.mirror.state.Runs = []contracts.Run{{ID: "r1", SessionID: "s1", Status: contracts.RunStatusRunning}}
			a.conversationNavigation("s1").draftSignal().Set("Separate draft")
			tt := ui.NewTesterWith(func() {
				k := a.phoneTokens()
				a.conversationQueue(k, conversationStatusOf(a.link.mirror.state, "s1").Queued)
				a.conversationActionSheet(k)
			}, float32(shape.width), 520, ui.TesterOptions{Dark: shape.dark})
			tt.Frame()
			for _, label := range []string{"2 queued", "First queued message"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			for _, label := range []string{"Send as steering", "Edit queued message", "Move down", "Remove queued message"} {
				if _, found := tt.AccessByRole(ui.RoleButton, label); !found {
					t.Errorf("missing usable queue action %q, visible: %v", label, tt.Texts())
				}
			}
			writeConversationActionShot(t, tt, "queued-actions-"+shape.name)
			if err := tt.Click("Edit queued message"); err != nil {
				t.Fatal(err)
			}
			if button, found := tt.AccessByRole(ui.RoleButton, "Save"); !found || button.Disabled {
				t.Fatalf("cannot edit a queued message: %+v", button)
			}
			if got := a.conversationNavigation("s1").draftSignal().Peek(); got != "Separate draft" {
				t.Fatalf("draft changed: %q", got)
			}
			writeConversationActionShot(t, tt, "queued-editor-"+shape.name)
		})
	}
}

func TestActiveQueueSheetTracksHostChanges(t *testing.T) {
	a := conversationActionApp(t)
	state := &a.link.mirror.state
	state.Queue = []contracts.QueuedMessage{{ID: "q1", SessionID: "s1", Text: "First"}, {ID: "q2", SessionID: "s1", Text: "Second"}}
	tt := build(t, a)
	defer tt.Close()
	if err := tt.Click("2 queued"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	state.Queue[1].Text = "Edited elsewhere"
	state.Queue[0], state.Queue[1] = state.Queue[1], state.Queue[0]
	a.hostProjectionChanged()
	tt.Advance(time.Second)
	changed, ok := tt.Find("Edited elsewhere")
	first, found := tt.Find("First")
	if !ok || !found || changed.Y >= first.Y || tt.HasText("Second") {
		t.Fatalf("stale list after edit and reorder: %v", tt.Texts())
	}
	if err := tt.Click("Edited elsewhere"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("Edit queued message"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	state.Queue = state.Queue[1:]
	a.hostProjectionChanged()
	tt.Advance(time.Second)
	if tt.HasText("Save") || !tt.HasText(a.t(i18n.MessageNoLongerQueued)) {
		t.Fatalf("stale editor after dispatch: %v", tt.Texts())
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("1 queued"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	state.Queue = nil
	a.hostProjectionChanged()
	tt.Advance(time.Second)
	if tt.HasText("Done") || tt.HasText("1 queued") || tt.HasText("0 queued") {
		t.Fatalf("open empty queue: %v", tt.Texts())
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
			if got := contracts.RetryableRunID(state, "s1"); got != tc.want {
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
	)
	a.conversationNavigation("s1").draftSignal().Set("Parent draft")
	tt := ui.NewTester(a.view, 360, 600)
	tt.Frame()
	if err := tt.Click("Agents"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Side chat") {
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
	if a.openSession != "s1" || a.conversationNavigation("s1").draftSignal().Peek() != "Parent draft" {
		t.Fatalf("back did not restore the parent and its draft: session %q", a.openSession)
	}
}
