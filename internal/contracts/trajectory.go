package contracts

import (
	"context"
	"time"

	"gcode/internal/model"
)

type ModelInvocation struct {
	SessionID string `json:"sessionId"`
	TurnID    string `json:"turnId,omitempty"`
	Source    string `json:"source"`
	model.Invocation
}

type ModelTrajectory struct {
	SessionID string            `json:"sessionId"`
	Records   []ModelInvocation `json:"records"`
	Truncated bool              `json:"truncated"`
}

// ModelTrajectorySummary is the metadata-only projection for a single conversation.
// Keep diagnostic bodies and free-form errors out of this wire shape.
type ModelTrajectorySummary struct {
	SessionID string             `json:"sessionId"`
	Calls     []ModelCallSummary `json:"calls"`
	Truncated bool               `json:"truncated"`
}

type ModelCallSummary struct {
	ID         string          `json:"id"`
	Attempt    int             `json:"attempt"`
	StartedAt  time.Time       `json:"startedAt"`
	DurationMS *int64          `json:"durationMs,omitempty"`
	Provider   string          `json:"provider"`
	ModelID    string          `json:"modelId"`
	Source     string          `json:"source,omitempty"`
	Status     ModelCallStatus `json:"status"`
	HTTPStatus int             `json:"httpStatus,omitempty"`
	Usage      *model.Usage    `json:"usage,omitempty"`
}

type ModelCallStatus string

const (
	ModelCallRunning   ModelCallStatus = "running"
	ModelCallCompleted ModelCallStatus = "completed"
	ModelCallFailed    ModelCallStatus = "failed"
)

// ModelTrajectoryService reads full diagnostics on demand, outside snapshots.
type ModelTrajectoryService interface {
	ReadModelTrajectory(context.Context, string) (ModelTrajectory, error)
}
