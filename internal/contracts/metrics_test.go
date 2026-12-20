package contracts

import (
	"testing"
	"time"
)

func TestExecutionMetricsCloneAndElapsed(t *testing.T) {
	start := time.Date(2026, 11, 12, 23, 59, 59, 0, time.UTC)
	original := ExecutionMetrics{
		Models: []ModelMetrics{{ProviderID: "p", Provider: "Provider", ModelID: "m", Totals: ModelRequestTotals{Requests: 1}}},
		ExecutionTime: ExecutionTime{WallKnown: true,
			WallDuration: time.Second,
			RunningSince: start.Add(2 * time.Second)},
	}
	clone := original.Clone()
	clone.Models[0].Totals.Requests = 9
	if original.Models[0].Totals.Requests != 1 {
		t.Fatal("clone aliases source slices")
	}
	if elapsed, known := original.Elapsed(start.Add(5 * time.Second)); !known || elapsed != 4*time.Second {
		t.Fatalf("elapsed = %v, known=%v, want 4s,true", elapsed, known)
	}
	unknown := ExecutionMetrics{}
	if elapsed, known := unknown.Elapsed(start); known || elapsed != 0 {
		t.Fatalf("unknown elapsed = %v, known=%v", elapsed, known)
	}
}

func TestConversationMetricsCloneDoesNotAliasMaps(t *testing.T) {
	value := ConversationMetrics{
		Summary: ExecutionMetrics{Models: []ModelMetrics{{ProviderID: "p"}}},
		Turns:   map[string]ExecutionMetrics{"turn": {Models: []ModelMetrics{{ModelID: "m"}}}},
	}
	clone := value.Clone()
	clone.Summary.Models[0].ProviderID = "changed"
	clone.Turns["turn"].Models[0].ModelID = "changed"
	delete(clone.Turns, "turn")
	if value.Summary.Models[0].ProviderID != "p" || len(value.Turns) != 1 || value.Turns["turn"].Models[0].ModelID != "m" {
		t.Fatal("conversation clone aliases nested values")
	}
}
