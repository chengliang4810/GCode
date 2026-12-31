package contracts

import (
	"context"
	"gcode/internal/model"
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
	Totals ModelRequestTotals `json:"totals"`
	Models []ModelMetrics     `json:"models,omitempty"`
	ExecutionTime
}

type RequestReading struct {
	Provider     string             `json:"provider,omitempty"`
	HTTPStatus   int                `json:"httpStatus,omitempty"`
	Tool         string             `json:"tool,omitempty"`
	HistoryCount int                `json:"historyCount,omitempty"`
	Stop         model.StopReason   `json:"stop,omitempty"`
	At           time.Time          `json:"at"`
	Duration     time.Duration      `json:"duration,omitempty"`
	Model        string             `json:"model"`
	TurnID       string             `json:"turnId,omitempty"`
	Failed       bool               `json:"failed,omitempty"`
	Handoff      bool               `json:"handoff,omitempty"`
	Summary      bool               `json:"summary,omitempty"`
	InputKnown   bool               `json:"inputKnown,omitempty"`
	OutputKnown  bool               `json:"outputKnown,omitempty"`
	Totals       ModelRequestTotals `json:"totals"`
}

type ConversationMetrics struct {
	Sources  []model.ContextSource       `json:"sources,omitempty"`
	Requests []RequestReading            `json:"requests,omitempty"`
	Summary  ExecutionMetrics            `json:"summary"`
	Turns    map[string]ExecutionMetrics `json:"turns,omitempty"`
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
	m.Sources = slices.Clone(m.Sources)
	m.Requests = slices.Clone(m.Requests)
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
