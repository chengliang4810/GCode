package contracts

import (
	"context"
	"slices"
	"time"
)

// ModelMetrics groups request accounting by the provider identity and model
// selected for the request. Provider is the display name captured at request
// time; ProviderID is the stable provider identity.
type ModelMetrics struct {
	ProviderID string             `json:"providerId"`
	Provider   string             `json:"provider"`
	ModelID    string             `json:"modelId"`
	Totals     ModelRequestTotals `json:"totals"`
}

type ExecutionTime struct {
	WallKnown    bool          `json:"wallKnown"`
	WallDuration time.Duration `json:"wallDuration"`
	RunningSince time.Time     `json:"runningSince"`
}

func (a *ExecutionTime) AddRun(run Run) {
	if run.StartedAt.IsZero() {
		return
	}
	a.WallKnown = true
	switch {
	case run.FinishedAt != nil:
		a.WallDuration += max(0, run.FinishedAt.Sub(run.StartedAt))
	case run.Status == RunStatusRunning:
		a.RunningSince = run.StartedAt
	default:
		a.WallDuration += time.Duration(max(0, run.DurationMS)) * time.Millisecond
	}
}

type ExecutionMetrics struct {
	Totals             ModelRequestTotals `json:"totals"`
	Models             []ModelMetrics     `json:"models,omitempty"`
	Turns              int                `json:"turns"`
	GenerationDuration time.Duration      `json:"generationDuration"`
	ToolDuration       time.Duration      `json:"toolDuration"`
	ExecutionTime
	Activity ActivitySummary `json:"activity"`
}

type ConversationMetrics struct {
	Summary ExecutionMetrics            `json:"summary"`
	Turns   map[string]ExecutionMetrics `json:"turns,omitempty"`
}

type ConversationMetricsSnapshot struct {
	Revision uint64
	Metrics  map[string]ConversationMetrics
}

// ConversationMetricsService reads the saved metrics of visible sessions on demand.
type ConversationMetricsService interface {
	ReadConversationMetrics(ctx context.Context, sessionIDs ...string) (ConversationMetricsSnapshot, error)
}

// Merge adds every durable ModelRequestTotals field. Boolean completeness is
// a lower-bound property, so any unrecorded input keeps the merged result
// unrecorded.
func (m ExecutionMetrics) Clone() ExecutionMetrics {
	m.Models = slices.Clone(m.Models)
	return m
}

// Elapsed returns the known closed wall time plus the currently running tail.
// A time before RunningSince contributes zero rather than a negative duration.
func (m ExecutionTime) Elapsed(now time.Time) (time.Duration, bool) {
	if !m.WallKnown {
		return 0, false
	}
	duration := m.WallDuration
	if duration < 0 {
		duration = 0
	}
	if !m.RunningSince.IsZero() {
		if running := now.Sub(m.RunningSince); running > 0 {
			duration += running
		}
	}
	return duration, true
}

// Clone returns an independent conversation metrics snapshot.
func (m ConversationMetrics) Clone() ConversationMetrics {
	m.Summary = m.Summary.Clone()
	if m.Turns != nil {
		cloned := make(map[string]ExecutionMetrics, len(m.Turns))
		for id, metrics := range m.Turns {
			cloned[id] = metrics.Clone()
		}
		m.Turns = cloned
	}
	return m
}
