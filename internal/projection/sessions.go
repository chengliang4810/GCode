package projection

import (
	"slices"

	"gcode/internal/contracts"
)

// ForSessions owns the selected data. An empty selection has no historical bodies.
func ForSessions(source contracts.Snapshot, sessionIDs []string) contracts.Snapshot {
	return forSessions(source, sessionIDs, source.ContextUsage)
}

func forSessions(source contracts.Snapshot, sessionIDs []string, contextUsage map[string]contracts.ContextUsage) contracts.Snapshot {
	selected := make(map[string]bool, len(sessionIDs))
	for _, id := range sessionIDs {
		selected[id] = true
	}
	out := source
	out.BackgroundTasks = nil
	for _, task := range source.BackgroundTasks {
		if selected[task.SessionID] {
			out.BackgroundTasks = append(out.BackgroundTasks, task)
		}
	}
	if source.Messages != nil {
		out.Messages = make(map[string][]contracts.Message, len(sessionIDs))
	}
	for _, id := range sessionIDs {
		if messages, ok := source.Messages[id]; ok {
			out.Messages[id] = messages
		}
	}
	out.Queue = nil
	for _, queued := range source.Queue {
		if selected[queued.SessionID] {
			out.Queue = append(out.Queue, queued)
		}
	}
	out.Changes = nil
	for _, change := range source.Changes {
		if change.SessionID == "" || selected[change.SessionID] {
			out.Changes = append(out.Changes, change)
		}
	}
	out.Terminals = nil
	for _, terminal := range source.Terminals {
		if terminal.SessionID == "" || selected[terminal.SessionID] {
			out.Terminals = append(out.Terminals, terminal)
		}
	}
	// Scope goals and per-turn statistics before cloning those two collections.
	out.Sessions, out.Metrics = nil, nil
	out = contracts.CloneSnapshot(out)
	out.Sessions = slices.Clone(source.Sessions)
	for i := range out.Sessions {
		s := &out.Sessions[i]
		if !selected[s.ID] {
			s.Goal = nil
		}
		*s = s.Clone()
	}
	// Category names belong to the selected statistics, never to frequent run patches.
	if source.ContextUsage != nil {
		out.ContextUsage = make(map[string]contracts.ContextUsage, len(source.ContextUsage))
		for id, value := range source.ContextUsage {
			value.Sources = nil
			out.ContextUsage[id] = value.Clone()
		}
	}
	if source.Metrics != nil {
		out.Metrics = make(map[string]contracts.ConversationMetrics, len(source.Metrics))
	}
	for id, metrics := range source.Metrics {
		if !selected[id] {
			metrics.Turns = nil
			metrics.Requests = nil
			metrics.Sources = nil
		} else if usage, ok := contextUsage[id]; ok {
			metrics.Sources = usage.Sources
		}
		out.Metrics[id] = metrics.Clone()
	}
	return out
}
