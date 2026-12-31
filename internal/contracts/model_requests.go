package contracts

import (
	"gcode/internal/model"
)

type ModelRequestTotals struct {
	Cost            model.Cost `json:"cost"`
	Requests        int        `json:"requests"`
	UnknownUsage    int        `json:"unknownUsage,omitempty"`
	Input           int64      `json:"input"`
	Output          int64      `json:"output"`
	Cached          int64      `json:"cached,omitempty"`
	CacheIncomplete bool       `json:"cacheIncomplete,omitempty"`
	CacheKnown      bool       `json:"cacheKnown,omitempty"`
	Unrecorded      bool       `json:"unrecorded,omitempty"`
}
