// Package accounting computes durable execution metrics without depending on
// the desktop UI, persistence implementation, or a live core instance.
package accounting

import (
	"gcode/internal/contracts"
)

// A copied assistant reply without an execution in this session has no local charge.
func Measure(sessionID string, messages []contracts.Message, requests []Attempt, runs []contracts.Run) (contracts.ExecutionMetrics, map[string]contracts.ExecutionMetrics) {
	var summary contracts.ExecutionMetrics
	turns := make(map[string]contracts.ExecutionMetrics, len(runs))
	for _, request := range requests {
		request.AddTo(&summary.Totals)
		if request.TurnID == "" {
			continue
		}
		item := turns[request.TurnID]
		request.AddTo(&item.Totals)
		item.Models = addModel(item.Models, request)
		turns[request.TurnID] = item
	}
	for _, run := range runs {
		if run.SessionID != sessionID {
			continue
		}
		summary.AddRun(run)
		item := turns[run.ID]
		item.AddRun(run)
		turns[run.ID] = item
	}
	for i := range messages {
		m := &messages[i]
		if m.Role != "assistant" || m.ModelID == "" || m.SessionID != "" && m.SessionID != sessionID {
			continue
		}
		if item, ok := turns[m.TurnID]; ok && item.Totals.Requests == 0 {
			item.Totals.Unrecorded = true
			turns[m.TurnID] = item
			summary.Totals.Unrecorded = true
		}
	}
	return summary, turns
}

func addModel(models []contracts.ModelMetrics, req Attempt) []contracts.ModelMetrics {
	for i, m := range models {
		if m.ProviderID == req.ProviderID && m.Provider == req.ProviderName && m.ModelID == req.ModelID {
			req.AddTo(&models[i].Totals)
			return models
		}
	}
	m := contracts.ModelMetrics{ProviderID: req.ProviderID, Provider: req.ProviderName, ModelID: req.ModelID}
	req.AddTo(&m.Totals)
	return append(models, m)
}
