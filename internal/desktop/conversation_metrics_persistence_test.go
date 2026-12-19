package desktop

import (
	"testing"
	"time"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSettledChildRefreshesVisibleParentMetrics(t *testing.T) {
	a := usageApp(t)
	parent, other := a.state.Sessions[0].ID, a.state.Sessions[1].ID
	a.selectSession(parent)
	a.sessionSubscriptionScope = []string{parent}
	a.sessionSubscriptionGeneration = 1
	a.state.Sessions = append(a.state.Sessions, contracts.Session{ID: "child", ParentSessionID: parent, SubagentType: "worker"})
	revision := a.state.Revision
	desktopExecute(t, a.service, contracts.SendMessage{Send: &contracts.SendRequest{SessionID: parent, Text: "Summarize"}})
	done := awaitDesktopSnapshot(t, a.service, parent, func(s contracts.Snapshot) bool {
		for _, session := range s.Sessions {
			if session.ID == parent {
				return session.Status == contracts.Idle && session.LastOutcome == "completed"
			}
		}
		return false
	})
	a.refreshSettledConversationMetrics(contracts.Event{SessionID: other, Revision: done.Revision})
	if a.conversationMetricsRead.revision >= done.Revision {
		t.Fatal("unrelated conversation refreshed the active metrics")
	}
	a.refreshSettledConversationMetrics(contracts.Event{SessionID: "child", Revision: done.Revision})
	a.refreshSettledConversationMetrics(contracts.Event{SessionID: parent, Revision: done.Revision})
	if a.state.Revision != revision || a.metricsFor(parent, "").totals.Input != 20 {
		t.Fatalf("scoped read disturbed event stream or left stale metrics: revision=%d metrics=%+v", a.state.Revision, a.state.Metrics[parent])
	}
	late := contracts.Snapshot{Revision: revision}
	a.adoptSnapshotConversationMetrics(&late)
	if late.Metrics[parent].Own.Totals.Input != 20 {
		t.Fatal("late snapshot rolled back fresh metrics")
	}
}

func TestStoppedConversationMetricsDoNotRecalculateOnScroll(t *testing.T) {
	start := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	finish := start.Add(time.Second)
	a := &App{state: contracts.Snapshot{
		Revision:      1,
		Sessions:      []contracts.Session{{ID: "session"}},
		Messages:      map[string][]contracts.Message{"session": {{ID: "message", TurnID: "turn", Blocks: []contracts.Block{{Tool: &contracts.ToolCall{ID: "tool", StartedAt: start, FinishedAt: &finish}}}}}},
		Runs:          []contracts.Run{{ID: "turn", SessionID: "session", StartedAt: start, FinishedAt: &finish, Status: "completed"}},
		ModelRequests: []contracts.ModelRequest{metricRequest("session", "turn", "provider", "request", 100, 20, time.Second)},
	}}
	accounting.Refresh(&a.state, []string{"session"})
	a.metricsFor("session", "")
	a.metricsFor("session", "turn")
	if allocs := testing.AllocsPerRun(30, func() { a.metricsFor("session", ""); a.metricsFor("session", "turn") }); allocs != 0 {
		t.Fatalf("scroll rebuilt stopped metrics: %.0f allocations", allocs)
	}
	a.state.ModelRequests = append(a.state.ModelRequests, metricRequest("session", "turn", "provider", "request2", 50, 10, time.Second))
	a.state.Revision++
	accounting.Refresh(&a.state, []string{"session"})
	if stats := a.metricsFor("session", ""); stats.totals.Requests != 2 {
		t.Fatal("new accounting did not invalidate metrics")
	}
}

func TestRunningMetricsOnlyAdvanceTheClock(t *testing.T) {
	start := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	now := start.Add(2 * time.Second)
	a := &App{now: func() time.Time { return now }, state: contracts.Snapshot{
		Revision:      1,
		Messages:      map[string][]contracts.Message{"session": nil},
		Sessions:      []contracts.Session{{ID: "session", Status: contracts.Working}},
		Runs:          []contracts.Run{{ID: "turn", SessionID: "session", StartedAt: start, Status: "running"}},
		ModelRequests: []contracts.ModelRequest{metricRequest("session", "turn", "provider", "request", 100, 20, time.Second)},
	}}
	accounting.Refresh(&a.state, []string{"session"})
	first := a.metricsFor("session", "")
	now = now.Add(3 * time.Second)
	later := a.metricsFor("session", "")
	if later.wallDuration-first.wallDuration != 3*time.Second || later.totals != first.totals {
		t.Fatal("clock or accounting changed incorrectly")
	}
	a.state.Runs[0].Status = "completed"
	finish := now
	a.state.Runs[0].FinishedAt = &finish
	a.state.Revision++
	accounting.Refresh(&a.state, []string{"session"})
	stopped := a.metricsFor("session", "")
	now = now.Add(time.Hour)
	if a.metricsFor("session", "").wallDuration != stopped.wallDuration {
		t.Fatal("stopped clock kept advancing")
	}
}

func TestSavedMetricsFollowSameRevisionDetails(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.sessionSubscriptionScope = []string{firstID}
	next := contracts.CloneSnapshot(a.state)
	next.Messages[firstID] = []contracts.Message{{ID: "loaded", SessionID: firstID, TurnID: "loaded-turn"}}
	next.ModelRequests = append(next.ModelRequests, metricRequest(firstID, "loaded-turn", "provider", "loaded-request", 100, 20, time.Second))
	accounting.Refresh(&next, []string{firstID})
	delete(a.state.Messages, firstID)

	before := a.metricsFor(firstID, "").totals.Requests
	a.apply(next)
	if after := a.metricsFor(firstID, "").totals.Requests; after != before+1 {
		t.Fatalf("same revision details retained old metrics: %d -> %d", before, after)
	}
	stale := contracts.CloneSnapshot(a.state)
	if stale.Revision > 0 {
		stale.Revision--
	}
	stale.ModelRequests = nil
	stale.Metrics = nil
	a.apply(stale)
	if a.metricsFor(firstID, "").totals.Requests != before+1 {
		t.Fatal("stale snapshot changed saved projection")
	}
}

// Restart/snapshot projections may contain summaries without historical bodies.
// Reading them must not need a client-side reconstruction or depend on revision.
func TestMetricsReadSavedSummaryWithoutExecutionRecords(t *testing.T) {
	a := &App{state: contracts.Snapshot{Metrics: map[string]contracts.ConversationMetrics{
		"session": {Own: contracts.ExecutionMetrics{Totals: contracts.ModelRequestTotals{Requests: 2, Input: 100}, WallKnown: true, WallDuration: 5 * time.Second}, OwnTurns: map[string]contracts.ExecutionMetrics{
			"turn": {Totals: contracts.ModelRequestTotals{Requests: 1, Input: 50}, WallKnown: true, WallDuration: 2 * time.Second},
		}},
	}}}
	for range 20 {
		a.state.Revision++
		if stats := a.metricsFor("session", ""); stats.totals.Input != 100 || stats.wallDuration != 5*time.Second {
			t.Fatal("saved conversation summary needs execution records")
		}
		if stats := a.metricsFor("session", "turn"); stats.totals.Input != 50 || stats.wallDuration != 2*time.Second {
			t.Fatal("saved reply summary needs execution records")
		}
	}
}

func TestActiveSavedMetricsRefreshClockWithoutOtherUIWork(t *testing.T) {
	a := testApp(t)
	now := a.now()
	a.now = func() time.Time { return now }
	a.state.Metrics = map[string]contracts.ConversationMetrics{"clock": {Own: contracts.ExecutionMetrics{
		Totals: contracts.ModelRequestTotals{Requests: 1}, WallKnown: true, RunningSince: now.Add(-2 * time.Second),
	}}}
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(a.palette.UI()); a.conversationMetricsView("clock") }, 700, 100)
	if tt.HasText("0 rounds 1 steps") || !tt.HasText("Time taken 2s") {
		t.Fatalf("missing initial saved clock: %v", tt.Texts())
	}
	now = now.Add(3 * time.Second)
	tt.Advance(time.Second)
	if !tt.HasText("Time taken 5s") {
		t.Fatal("active saved clock depended on another UI event")
	}
}
