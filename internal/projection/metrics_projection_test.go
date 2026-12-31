package projection

import (
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestSnapshotOwnsDurableStatisticsAndScopesTurnDetails(t *testing.T) {
	source := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "main"}, {ID: "child"}},
		Metrics: map[string]contracts.ConversationMetrics{
			"main":  {Summary: contracts.ExecutionMetrics{Models: []contracts.ModelMetrics{{Provider: "saved"}}}, Turns: map[string]contracts.ExecutionMetrics{"run": {Totals: contracts.ModelRequestTotals{Requests: 1}}}},
			"child": {Summary: contracts.ExecutionMetrics{ExecutionTime: contracts.ExecutionTime{WallKnown: true}}, Turns: map[string]contracts.ExecutionMetrics{"child-run": {Totals: contracts.ModelRequestTotals{Requests: 1}}}},
		},
	}
	copied := contracts.CloneSnapshot(source)
	value := copied.Metrics["main"]
	value.Summary.Models[0].Provider = "edited"
	delete(value.Turns, "run")
	if source.Metrics["main"].Summary.Models[0].Provider != "saved" || len(source.Metrics["main"].Turns) != 1 {
		t.Fatal("snapshot statistics alias core data")
	}
	projected := ForSessions(source, []string{"main"})
	if len(projected.Metrics["main"].Turns) != 1 || len(projected.Metrics["child"].Turns) != 0 || !projected.Metrics["child"].Summary.WallKnown {
		t.Fatal("projection lost aggregate or leaked unrequested turn detail")
	}
	projected.Metrics["main"].Summary.Models[0].Provider = "changed"
	delete(projected.Metrics["main"].Turns, "run")
	if source.Metrics["main"].Summary.Models[0].Provider != "saved" || len(source.Metrics["main"].Turns) != 1 || len(source.Metrics["child"].Turns) != 1 {
		t.Fatal("editing projected statistics changed the source")
	}
}

func TestSessionProjectionOwnsSelectedRecordsAndScopesPrivateDetails(t *testing.T) {
	since := time.Unix(42, 0)
	source := contracts.Snapshot{
		Sessions: []contracts.Session{
			{ID: "selected", Goal: &contracts.SessionGoal{ActiveSince: &since}, SourceContext: &contracts.ConversationSourceContext{Branch: "main"}},
			{ID: "hidden", Goal: &contracts.SessionGoal{Objective: "private"}},
		},
		Messages: map[string][]contracts.Message{
			"selected": {{ID: "a", Blocks: []contracts.Block{{Kind: "text", Text: "original"}}}},
			"hidden":   {{ID: "b"}},
		},
		Queue: []contracts.QueuedMessage{
			{ID: "q", SessionID: "selected", Attachments: []contracts.Attachment{{Name: "note.txt"}}},
			{ID: "hidden", SessionID: "hidden"},
		},
		BackgroundTasks: []contracts.BackgroundTask{{SessionID: "selected"}, {SessionID: "hidden"}},
		Changes:         []contracts.Change{{ID: "global"}, {ID: "hidden", SessionID: "hidden"}},
		Terminals:       []contracts.Terminal{{ID: "global"}, {ID: "hidden", SessionID: "hidden"}},
	}
	summary := ForSessions(source, nil)
	if summary.Messages == nil || len(summary.Messages)+len(summary.Queue)+len(summary.BackgroundTasks) != 0 || summary.Sessions[0].Goal != nil {
		t.Fatal("summary leaked scoped detail or discarded the explicit message map")
	}
	ids := []string{"selected", "selected", "unknown"}
	domains := []contracts.Domain{contracts.DomainSessions, contracts.DomainMessages, contracts.DomainQueue, contracts.DomainBackgroundTasks, contracts.DomainChanges, contracts.DomainTerminals}
	for _, view := range []contracts.Snapshot{ForSessions(source, ids), SelectSections(source, domains, ids).State} {
		if len(view.Sessions) != 2 || view.Sessions[0].Goal == nil || view.Sessions[1].Goal != nil ||
			len(view.Messages) != 1 || len(view.Messages["selected"]) != 1 || len(view.Queue) != 1 || view.Queue[0].ID != "q" ||
			len(view.BackgroundTasks) != 1 || view.BackgroundTasks[0].SessionID != "selected" ||
			len(view.Terminals) != 1 || view.Terminals[0].ID != "global" || len(view.Changes) != 1 || view.Changes[0].ID != "global" {
			t.Fatal("snapshot and sections must respect the same subscription")
		}
		*view.Sessions[0].Goal.ActiveSince = time.Time{}
		view.Sessions[0].SourceContext.Branch = "other"
		view.Messages["selected"][0].Blocks[0].Text = "edit"
		view.Queue[0].Attachments[0].Name = "edit"
		if since.Unix() != 42 || source.Sessions[1].Goal == nil || source.Sessions[0].SourceContext.Branch != "main" ||
			source.Messages["selected"][0].Blocks[0].Text != "original" || source.Queue[0].Attachments[0].Name != "note.txt" {
			t.Fatal("editing a subscriber's copy changed host data")
		}
	}
}
