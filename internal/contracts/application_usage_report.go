package contracts

import (
	"context"
	"gcode/internal/model"
	"time"
)

type ApplicationUsageSummary struct {
	Cost               model.Cost `json:"cost"`
	Total              int64      `json:"total"`
	Input              int64      `json:"input"`
	Output             int64      `json:"output"`
	Cached             int64      `json:"cached"`
	Peak               int64      `json:"peak"`
	LongestSessionMS   int64      `json:"longestSessionMs"`
	CurrentStreak      int        `json:"currentStreak"`
	LongestStreak      int        `json:"longestStreak"`
	UnknownModelTokens int64      `json:"unknownModelTokens"`
}

type ApplicationUsageDay struct {
	Cost   model.Cost            `json:"cost"`
	Date   time.Time             `json:"date"`
	Tokens int64                 `json:"tokens"`
	Turns  int                   `json:"turns"`
	Tools  int                   `json:"tools"`
	Models map[string]ModelUsage `json:"models,omitempty"`
}

type ApplicationUsageReport struct {
	Summary ApplicationUsageSummary        `json:"summary"`
	Days    map[string]ApplicationUsageDay `json:"days"`
}

type ModelUsage struct {
	Tokens int64      `json:"tokens"`
	Cost   model.Cost `json:"cost"`
}
type ApplicationUsage struct {
	Report      ApplicationUsageReport `json:"report"`
	GeneratedAt time.Time              `json:"generatedAt"`
}
type ApplicationUsageService interface {
	ReadApplicationUsage(context.Context) (ApplicationUsage, error)
}
