package contracts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

type LegionAction string

const (
	LegionCreateSquad LegionAction = "create_squad"
	LegionUpdateSquad LegionAction = "update_squad"
	LegionDeleteSquad LegionAction = "delete_squad"
	LegionDeploy      LegionAction = "deploy"
	LegionConfirm     LegionAction = "confirm"
	LegionRework      LegionAction = "rework"
	LegionAccept      LegionAction = "accept"
	LegionRetry       LegionAction = "retry"
	LegionStop        LegionAction = "stop"
)

type LegionTemplate string

const (
	LegionLight    LegionTemplate = "light"
	LegionStandard LegionTemplate = "standard"
	LegionAssault  LegionTemplate = "assault"
)

type LegionRole string

const (
	LegionCommander LegionRole = "commander"
	LegionScout     LegionRole = "scout"
	LegionEngineer  LegionRole = "engineer"
	LegionReviewer  LegionRole = "reviewer"
)

type LegionStage string

const (
	LegionScouting           LegionStage = "scouting"
	LegionPlanning           LegionStage = "planning"
	LegionAwaitingPlan       LegionStage = "awaiting_plan"
	LegionImplementing       LegionStage = "implementing"
	LegionReviewing          LegionStage = "reviewing"
	LegionChangesRequested   LegionStage = "changes_requested"
	LegionFinalizing         LegionStage = "finalizing"
	LegionAwaitingAcceptance LegionStage = "awaiting_acceptance"
	LegionAccepted           LegionStage = "accepted"
	LegionFailed             LegionStage = "failed"
	LegionStopping           LegionStage = "stopping"
	LegionStopped            LegionStage = "stopped"
)

type LegionJobStatus string

const (
	LegionJobPending  LegionJobStatus = "pending"
	LegionJobStarting LegionJobStatus = "starting"
	LegionJobRunning  LegionJobStatus = "running"
	LegionJobDone     LegionJobStatus = "done"
	LegionJobFailed   LegionJobStatus = "failed"
	LegionJobStopping LegionJobStatus = "stopping"
	LegionJobStopped  LegionJobStatus = "stopped"
)

type LegionState struct {
	Squads     []LegionSquad     `json:"squads"`
	Operations []LegionOperation `json:"operations"`
}

type LegionStats struct {
	Operations int `json:"operations"`
	Wins       int `json:"wins"`
	Reworks    int `json:"reworks"`
	Stopped    int `json:"stopped"`
}

type LegionMember struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Role         LegionRole  `json:"role"`
	Agent        string      `json:"agent,omitempty"`
	ModelID      string      `json:"modelId,omitempty"`
	Reasoning    string      `json:"reasoning,omitempty"`
	Area         string      `json:"area,omitempty"`
	Instructions string      `json:"instructions,omitempty"`
	Stats        LegionStats `json:"stats"`
}

// DefaultLegionMembers returns an editable roster. The service assigns IDs on save.
func DefaultLegionMembers(template LegionTemplate) []LegionMember {
	members := []LegionMember{{Name: "指挥官", Role: LegionCommander, Agent: "Plan"}}
	if template == LegionStandard || template == "" {
		members = append(members, LegionMember{Name: "侦察员", Role: LegionScout, Agent: "Explore"})
	}
	count := 2
	switch template {
	case LegionLight:
		count = 1
	case LegionAssault:
		count = 3
	}
	for _, name := range []string{"Alpha", "Bravo", "Charlie"}[:count] {
		members = append(members, LegionMember{Name: name, Role: LegionEngineer, Agent: "general-purpose"})
	}
	return append(members, LegionMember{Name: "审查员", Role: LegionReviewer, Agent: "Explore"})
}

type LegionSquad struct {
	ID         string         `json:"id"`
	ProjectID  string         `json:"projectId"`
	Name       string         `json:"name"`
	Template   LegionTemplate `json:"template"`
	Members    []LegionMember `json:"members"`
	Orders     string         `json:"orders,omitempty"`
	Objectives string         `json:"objectives,omitempty"`
	Stats      LegionStats    `json:"stats"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
}

type LegionAssignment struct {
	MemberID string   `json:"memberId"`
	Task     string   `json:"task"`
	Paths    []string `json:"paths"`
}

type LegionJob struct {
	ID           string          `json:"id"`
	MemberID     string          `json:"memberId"`
	Stage        LegionStage     `json:"stage"`
	Status       LegionJobStatus `json:"status"`
	Round        int             `json:"round"`
	Task         string          `json:"task"`
	Feedback     string          `json:"feedback,omitempty"`
	Paths        []string        `json:"paths,omitempty"`
	SessionID    string          `json:"sessionId,omitempty"`
	WorktreePath string          `json:"worktreePath,omitempty"`
	Branch       string          `json:"branch,omitempty"`
	Output       string          `json:"output,omitempty"`
	Error        string          `json:"error,omitempty"`
	CreatedAt    time.Time       `json:"createdAt"`
	StartedAt    time.Time       `json:"startedAt,omitzero"`
	FinishedAt   time.Time       `json:"finishedAt,omitzero"`
}

type LegionOperation struct {
	ID          string             `json:"id"`
	ProjectID   string             `json:"projectId"`
	SquadID     string             `json:"squadId"`
	SquadName   string             `json:"squadName"`
	Template    LegionTemplate     `json:"template"`
	Members     []LegionMember     `json:"members"`
	Orders      string             `json:"orders,omitempty"`
	Objectives  string             `json:"objectives,omitempty"`
	Task        string             `json:"task"`
	Stage       LegionStage        `json:"stage"`
	Round       int                `json:"round"`
	Plan        string             `json:"plan,omitempty"`
	Assignments []LegionAssignment `json:"assignments,omitempty"`
	Jobs        []LegionJob        `json:"jobs"`
	Review      string             `json:"review,omitempty"`
	Feedback    string             `json:"feedback,omitempty"`
	WinnerID    string             `json:"winnerId,omitempty"`
	Summary     string             `json:"summary,omitempty"`
	Error       string             `json:"error,omitempty"`
	CreatedAt   time.Time          `json:"createdAt"`
	UpdatedAt   time.Time          `json:"updatedAt"`
	FinishedAt  time.Time          `json:"finishedAt,omitzero"`
}

func (o LegionOperation) Active() bool {
	return o.Stage != LegionAccepted && o.Stage != LegionStopped
}

func (s LegionState) Clone() LegionState {
	s.Squads = slices.Clone(s.Squads)
	for i := range s.Squads {
		s.Squads[i].Members = slices.Clone(s.Squads[i].Members)
	}
	s.Operations = slices.Clone(s.Operations)
	for i := range s.Operations {
		op := &s.Operations[i]
		op.Members = slices.Clone(op.Members)
		op.Jobs = slices.Clone(op.Jobs)
		for j := range op.Jobs {
			op.Jobs[j].Paths = slices.Clone(op.Jobs[j].Paths)
		}
		op.Assignments = slices.Clone(op.Assignments)
		for j := range op.Assignments {
			op.Assignments[j].Paths = slices.Clone(op.Assignments[j].Paths)
		}
	}
	return s
}

type EditLegion struct {
	Action      LegionAction   `json:"action"`
	ProjectID   string         `json:"projectId,omitempty"`
	SquadID     string         `json:"squadId,omitempty"`
	OperationID string         `json:"operationId,omitempty"`
	Name        string         `json:"name,omitempty"`
	Template    LegionTemplate `json:"template,omitempty"`
	Members     []LegionMember `json:"members,omitempty"`
	Orders      string         `json:"orders,omitempty"`
	Objectives  string         `json:"objectives,omitempty"`
	Task        string         `json:"task,omitempty"`
	Feedback    string         `json:"feedback,omitempty"`
	MemberID    string         `json:"memberId,omitempty"`
}

func (c EditLegion) Clone() EditLegion {
	c.Members = slices.Clone(c.Members)
	return c
}

func (c EditLegion) Freeze() Operation { return c.Clone() }

func (c EditLegion) Apply(ctx context.Context, to Mutations) error {
	return to.EditLegion(ctx, c)
}

func (c EditLegion) Validate() error {
	switch c.Action {
	case LegionCreateSquad:
		if strings.TrimSpace(c.ProjectID) == "" {
			return errors.New("legion project ID is required")
		}
	case LegionUpdateSquad, LegionDeleteSquad, LegionDeploy:
		if strings.TrimSpace(c.SquadID) == "" {
			return errors.New("legion squad ID is required")
		}
		if c.Action == LegionDeploy && strings.TrimSpace(c.Task) == "" {
			return errors.New("legion task is required")
		}
		if c.Action == LegionUpdateSquad && (len(c.Members) == 0 || strings.TrimSpace(c.Name) == "") {
			return errors.New("legion squad name and members are required")
		}
	case LegionConfirm, LegionRework, LegionAccept, LegionRetry, LegionStop:
		if strings.TrimSpace(c.OperationID) == "" {
			return errors.New("legion operation ID is required")
		}
		if c.Action == LegionRework && strings.TrimSpace(c.Feedback) == "" {
			return errors.New("legion rework feedback is required")
		}
	default:
		return errors.New("unknown legion action")
	}
	switch c.Template {
	case "", LegionLight, LegionStandard, LegionAssault:
		return nil
	}
	return errors.New("unknown legion template")
}
