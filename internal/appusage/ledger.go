package appusage

import (
	"maps"
	"slices"
	"time"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

// Only the session that issued a request owns it. Branches copy messages, never requests.
type Ledger map[string]Session

type Session struct {
	DurationMS int64    `json:"durationMs,omitempty"`
	Requests   []Record `json:"requests,omitempty"`
	cached     *rollup
}

type Record struct {
	At      time.Time   `json:"at"`
	ModelID string      `json:"modelId"`
	Usage   model.Usage `json:"usage"`
	Cost    model.Cost  `json:"cost"`
	Turn    bool        `json:"turn,omitempty"`
	Tools   int         `json:"tools,omitempty"`
}

func (l Ledger) Restore(committed Ledger, unavailable []string) Ledger {
	result := maps.Clone(l)
	if result == nil {
		result = make(Ledger)
	}
	for _, id := range unavailable {
		if saved, ok := committed[id]; ok {
			result[id] = saved
		} else {
			delete(result, id)
		}
	}
	return result
}

func (l *Ledger) Refresh(state *contracts.Snapshot, attempts accounting.Attempts, loaded func(string) bool, dirty []string) bool {
	valid := make(map[string]bool, len(state.Sessions))
	for _, s := range state.Sessions {
		valid[s.ID] = true
	}
	changed := false
	for id := range *l {
		if !valid[id] {
			delete(*l, id)
			changed = true
		}
	}
	pending := make(Ledger, len(dirty))
	for _, id := range dirty {
		if valid[id] && loaded(id) {
			pending[id] = fromAttempts(attempts[id])
		}
	}
	if len(pending) == 0 {
		return changed
	}
	if *l == nil {
		*l = make(Ledger)
	}
	for _, run := range state.Runs {
		next, ok := pending[run.SessionID]
		if !ok || run.Status != contracts.RunStatusCompleted {
			continue
		}
		next.DurationMS += max(0, run.DurationMS)
		pending[run.SessionID] = next
	}
	for id, next := range pending {
		if old, ok := (*l)[id]; ok && old.DurationMS == next.DurationMS && slices.Equal(old.Requests, next.Requests) {
			continue
		}
		(*l)[id] = next
		changed = true
	}
	return changed
}

func fromAttempts(attempts []accounting.Attempt) Session {
	next := Session{Requests: make([]Record, 0, len(attempts))}
	turns := make(map[string]bool)
	for _, q := range attempts {
		first := q.TurnID != "" && !turns[q.TurnID]
		if first {
			turns[q.TurnID] = true
		}
		id := q.ModelID
		if id != "" && q.ProviderID != "" {
			id = q.ProviderID + "/" + id
		}
		next.Requests = append(next.Requests, Record{At: q.CreatedAt, ModelID: id, Usage: q.Usage, Cost: q.Cost, Turn: first, Tools: q.ToolCount})
	}
	return next
}
