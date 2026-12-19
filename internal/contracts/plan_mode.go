package contracts

import (
	"context"
	"errors"
)

const MaxPlanBytes = 256 << 10

var ErrPlanChanged = errors.New("the plan changed, reopen it before continuing")

type PlanDocument struct {
	SessionID string `json:"sessionId"`
	ID        string `json:"id"`
	Markdown  string `json:"markdown"`
	Path      string `json:"path"`
}

type PlanEdit struct {
	SessionID string `json:"sessionId"`
	PlanID    string `json:"planId"`
	Markdown  string `json:"markdown"`
}

type PlanExport struct {
	SessionID    string `json:"sessionId"`
	PlanID       string `json:"planId"`
	RelativePath string `json:"relativePath"`
}

type PlanService interface {
	SetPlanMode(ctx context.Context, sessionID string, enabled bool) error
	ReadPlan(ctx context.Context, sessionID string) (PlanDocument, error)
	SavePlan(context.Context, PlanEdit) (PlanDocument, error)
	ExportPlan(context.Context, PlanExport) (string, error)
	ConfirmPlan(ctx context.Context, sessionID, planID string) error
}

func (s Session) CanChangePlanMode() bool {
	return s.ID != "" && !s.Archived && !s.ManagedExecution() && s.Status != Working && s.Status != AwaitingInput && !s.Goal.Running()
}
