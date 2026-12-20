package contracts

import (
	"time"

	"gcode/internal/model"
)

// ModelRequestTotals only pairs output tokens with their own measured decode
// duration. Averaging individual TPS values would overweight short requests.
type ModelRequestTotals struct {
	Cost               model.Cost    `json:"cost"`
	Requests           int           `json:"requests"`
	UnknownUsage       int           `json:"unknownUsage"`
	DecodeRequests     int           `json:"decodeRequests"`
	Input              int64         `json:"input"`
	Output             int64         `json:"output"`
	Cached             int64         `json:"cached"`
	DecodeTokens       int64         `json:"decodeTokens"`
	DecodeDuration     time.Duration `json:"decodeDuration"`
	Unrecorded         bool          `json:"unrecorded"`
	CacheRequests      int           `json:"cacheRequests"`
	CacheInputTokens   int64         `json:"cacheInputTokens"`
	CacheReadTokens    int64         `json:"cacheReadTokens"`
	TimedRequests      int           `json:"timedRequests"`
	FirstTokenRequests int           `json:"firstTokenRequests"`
	RequestDuration    time.Duration `json:"requestDuration"`
	FirstTokenLatency  time.Duration `json:"firstTokenLatency"`
}

func (s ModelRequestTotals) CacheHitFraction() (float64, bool) {
	if s.CacheInputTokens <= 0 {
		return 0, false
	}
	return float64(s.CacheReadTokens) / float64(s.CacheInputTokens), true
}

func (s ModelRequestTotals) TokensPerSecond() (float64, bool) {
	if s.DecodeDuration <= 0 {
		return 0, false
	}
	return float64(s.DecodeTokens) / s.DecodeDuration.Seconds(), true
}
