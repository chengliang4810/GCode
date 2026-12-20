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
	CreatedAt          time.Time     `json:"createdAt"`
	ToolCount          int           `json:"toolCount,omitempty"`
	Cost               model.Cost    `json:"cost"`
	TurnID             string        `json:"turnId,omitempty"`
	ProviderID         string        `json:"providerId"`
	ProviderName       string        `json:"providerName"`
	ModelID            string        `json:"modelId"`
	Usage              model.Usage   `json:"usage"`
	DecodeDuration     time.Duration `json:"decodeDuration"`
	RequestDuration    time.Duration `json:"requestDuration"`
	FirstTokenLatency  time.Duration `json:"firstTokenLatency"`
	FirstTokenObserved bool          `json:"firstTokenObserved"`
}

func (request Attempt) AddTo(s *contracts.ModelRequestTotals) {
	s.Requests++
	s.Cost.Add(request.Cost)
	if !request.Usage.Known {
		s.UnknownUsage++
	}
	s.Input += int64(max(0, request.Usage.Input))
	s.Output += int64(max(0, request.Usage.Output))
	s.Cached += int64(max(0, request.Usage.Cached))
	if request.RequestDuration > 0 {
		s.TimedRequests++
		s.RequestDuration += request.RequestDuration
	}
	if request.FirstTokenObserved && request.FirstTokenLatency >= 0 {
		s.FirstTokenRequests++
		s.FirstTokenLatency += request.FirstTokenLatency
	}
	if request.Usage.CacheKnown && request.Usage.Input >= 0 &&
		request.Usage.Cached >= 0 && request.Usage.Cached <= request.Usage.Input {
		s.CacheRequests++
		s.CacheInputTokens += int64(request.Usage.Input)
		s.CacheReadTokens += int64(request.Usage.Cached)
	}
	if request.Usage.OutputKnown && request.DecodeDuration > 0 {
		s.DecodeRequests++
		s.DecodeTokens += int64(max(0, request.Usage.Output))
		s.DecodeDuration += request.DecodeDuration
	}
}
