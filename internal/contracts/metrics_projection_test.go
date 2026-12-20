package contracts

import "testing"

func TestSnapshotOwnsDurableStatisticsAndScopesTurnDetails(t *testing.T) {
	source := Snapshot{
		Sessions: []Session{{ID: "main"}, {ID: "child"}},
		Metrics: map[string]ConversationMetrics{
			"main":  {Summary: ExecutionMetrics{Models: []ModelMetrics{{Provider: "saved"}}}, Turns: map[string]ExecutionMetrics{"run": {Totals: ModelRequestTotals{Requests: 1}}}},
			"child": {Summary: ExecutionMetrics{ExecutionTime: ExecutionTime{WallKnown: true}}, Turns: map[string]ExecutionMetrics{"child-run": {Totals: ModelRequestTotals{Requests: 1}}}},
		},
	}
	copied := CloneSnapshot(source)
	value := copied.Metrics["main"]
	value.Summary.Models[0].Provider = "edited"
	delete(value.Turns, "run")
	if source.Metrics["main"].Summary.Models[0].Provider != "saved" || len(source.Metrics["main"].Turns) != 1 {
		t.Fatal("snapshot statistics alias core data")
	}
	projection := SessionProjection(source, []string{"main"})
	if len(projection.Metrics["main"].Turns) != 1 || len(projection.Metrics["child"].Turns) != 0 || !projection.Metrics["child"].Summary.WallKnown {
		t.Fatal("projection lost aggregate or leaked unrequested turn detail")
	}

}
