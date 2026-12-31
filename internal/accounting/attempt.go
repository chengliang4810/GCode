package accounting

import (
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type Attempts map[string][]Attempt

func (a Attempts) Record(sessionID string, request Attempt) {
	a[sessionID] = append(a[sessionID], request)
}

type Attempt struct {
	HTTPStatus   int              `json:"httpStatus,omitempty"`
	Tool         string           `json:"tool,omitempty"`
	HistoryCount int              `json:"historyCount,omitempty"`
	Stop         model.StopReason `json:"stop,omitempty"`
	Duration     time.Duration    `json:"duration,omitempty"`
	Failed       bool             `json:"failed,omitempty"`
	Handoff      bool             `json:"handoff,omitempty"`
	Summary      bool             `json:"summary,omitempty"`
	CreatedAt    time.Time        `json:"createdAt"`
	ToolCount    int              `json:"toolCount,omitempty"`
	Cost         model.Cost       `json:"cost"`
	TurnID       string           `json:"turnId,omitempty"`
	ProviderID   string           `json:"providerId"`
	ProviderName string           `json:"providerName"`
	ModelID      string           `json:"modelId"`
	Usage        model.Usage      `json:"usage"`
}

func (request Attempt) AddTo(s *contracts.ModelRequestTotals) {
	s.Requests++
	s.Cost.Add(request.Cost)
	if !request.Usage.Known {
		s.UnknownUsage++
	}
	s.Input += int64(max(0, request.Usage.Input))
	s.Output += int64(max(0, request.Usage.Output))
	if request.Usage.CacheKnown && request.Usage.Cached >= 0 && request.Usage.Cached <= request.Usage.Input {
		s.Cached += int64(request.Usage.Cached)
		s.CacheKnown = true
	} else if request.Usage.Input > 0 {
		s.CacheIncomplete = true
	}
}
