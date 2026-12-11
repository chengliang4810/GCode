package desktop

import (
	"maps"
	"slices"

	"gcode/internal/contracts"
)

type conversationMetricsRead struct {
	pending  bool
	required uint64
	revision uint64
}

// Statistics can contain a long turn history. Refresh the visible conversations
// after settlement instead of adding that history to every subscriber's patch.
func (a *App) refreshSettledConversationMetrics(event contracts.Event) {
	scope := a.sessionSubscriptionScope
	for id, remaining := event.SessionID, len(a.state.Sessions)+1; id != "" && remaining > 0; remaining-- {
		if slices.Contains(scope, id) {
			a.conversationMetricsRead.required = max(a.conversationMetricsRead.required, event.Revision)
			a.readConversationMetrics()
			return
		}
		index := slices.IndexFunc(a.state.Sessions, func(session contracts.Session) bool { return session.ID == id })
		if index < 0 || a.state.Sessions[index].SubagentType == "" {
			return
		}
		id = a.state.Sessions[index].ParentSessionID
	}
}

func (a *App) readConversationMetrics() {
	state := &a.conversationMetricsRead
	reader, ok := a.service.(contracts.ConversationMetricsService)
	if !ok || state.pending || state.revision >= state.required {
		return
	}
	state.pending = true
	required := state.required
	scope := slices.Clone(a.sessionSubscriptionScope)
	generation := a.sessionSubscriptionGeneration
	a.backgroundTask(func() func() {
		snapshot, err := reader.ReadConversationMetrics(a.ctx, scope...)
		return func() {
			if !a.sessionGenerationCurrent(generation, scope) {
				return
			}
			state.pending = false
			if err == nil && snapshot.Revision >= max(required, state.revision) {
				state.revision = snapshot.Revision
				a.state.Metrics = replaceScopedConversationMetrics(a.state.Metrics, snapshot.Metrics, scope)
				a.publishConversationMetrics()
				a.sessionInfoProjection = sessionInfoProjection{}
			}
			if state.required > required {
				a.readConversationMetrics()
			}
		}
	})
}

func (a *App) adoptSnapshotConversationMetrics(snapshot *contracts.Snapshot) {
	if snapshot.Revision >= a.conversationMetricsRead.revision {
		a.conversationMetricsRead.revision = snapshot.Revision
		return
	}
	snapshot.Metrics = replaceScopedConversationMetrics(snapshot.Metrics, a.state.Metrics, a.sessionSubscriptionScope)
}

func replaceScopedConversationMetrics(previous, current map[string]contracts.ConversationMetrics, scope []string) map[string]contracts.ConversationMetrics {
	merged := make(map[string]contracts.ConversationMetrics, len(previous)+len(scope))
	maps.Copy(merged, previous)
	for _, id := range scope {
		if metrics, ok := current[id]; ok {
			merged[id] = metrics
		} else {
			delete(merged, id)
		}
	}
	return merged
}
