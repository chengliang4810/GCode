package accounting

import "gcode/internal/contracts"

func Refresh(state *contracts.Snapshot, attempts Attempts, dirty []string) {
	if state.Metrics == nil {
		state.Metrics = make(map[string]contracts.ConversationMetrics)
	}
	valid := make(map[string]bool, len(state.Sessions))
	for _, session := range state.Sessions {
		valid[session.ID] = true
	}
	for id := range state.Metrics {
		if !valid[id] {
			delete(state.Metrics, id)
		}
	}
	sessions := make(map[string][]contracts.Run, len(dirty))
	for _, id := range dirty {
		if _, ok := state.Messages[id]; ok && valid[id] {
			sessions[id] = nil
		}
	}
	if len(sessions) == 0 {
		return
	}
	for _, run := range state.Runs {
		if _, ok := sessions[run.SessionID]; ok {
			sessions[run.SessionID] = append(sessions[run.SessionID], run)
		}
	}
	for id, runs := range sessions {
		summary, turns := Measure(id, state.Messages[id], attempts[id], runs)
		var readings []contracts.RequestReading
		if len(attempts[id]) > 0 {
			readings = make([]contracts.RequestReading, len(attempts[id]))
		}
		for i, req := range attempts[id] {
			u := req.Usage
			readings[i] = contracts.RequestReading{
				At: req.CreatedAt, Duration: req.Duration, Provider: req.ProviderName, Model: req.ModelID, TurnID: req.TurnID,
				HTTPStatus: req.HTTPStatus, Tool: req.Tool, HistoryCount: req.HistoryCount, Stop: req.Stop,
				Failed: req.Failed, Handoff: req.Handoff, Summary: req.Summary,
				InputKnown: u.Known || u.InputKnown, OutputKnown: u.Known || u.OutputKnown,
			}
			req.AddTo(&readings[i].Totals)
		}
		state.Metrics[id] = contracts.ConversationMetrics{Summary: summary, Turns: turns, Requests: readings}
	}
}
