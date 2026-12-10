package contracts

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type GoalStatus string

const (
	GoalActive   GoalStatus = "active"
	GoalPaused   GoalStatus = "paused"
	GoalComplete GoalStatus = "complete"
)

type GoalPhase string

const (
	GoalQueued    GoalPhase = "queued"
	GoalWorking   GoalPhase = "working"
	GoalVerifying GoalPhase = "verifying"
	GoalWaiting   GoalPhase = "waiting"
)

type GoalWaitKind string

const (
	GoalWaitRetry    GoalWaitKind = "retry"
	GoalWaitStorage  GoalWaitKind = "storage"
	GoalWaitModel    GoalWaitKind = "model"
	GoalWaitProgress GoalWaitKind = "progress"
	GoalWaitInput    GoalWaitKind = "input"
	GoalWaitExternal GoalWaitKind = "external"
	GoalWaitContext  GoalWaitKind = "context"
	GoalWaitTask     GoalWaitKind = "task"
)

type GoalWait struct {
	Kind        GoalWaitKind `json:"kind"`
	RetryAt     *time.Time   `json:"retryAt,omitempty"`
	ResumePhase GoalPhase    `json:"resumePhase"`
}

type GoalInput struct {
	InputText  string            `json:"inputText,omitempty"`
	References []PromptReference `json:"references,omitempty"`
	Objective  string            `json:"objective"`
}

type GoalEditInput struct {
	Objective        string `json:"objective"`
	ExpectedRevision uint64 `json:"expectedRevision"`
}

func (g GoalEditInput) Validate() error {
	if err := (GoalInput{Objective: g.Objective}).Validate(); err != nil {
		return err
	}
	return nil
}

func (g GoalInput) Validate() error {
	objective := strings.TrimSpace(g.Objective)
	if objective == "" || utf8.RuneCountInString(objective) > 4000 {
		return errors.New("goal objective must contain 1 to 4000 characters")
	}
	return nil
}

type GoalVerification struct {
	Iteration  int       `json:"iteration"`
	Passed     bool      `json:"passed"`
	Reason     string    `json:"reason"`
	NextAction string    `json:"nextAction,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// SessionGoal is authoritative core state, not a projection of transcript text.
type SessionGoal struct {
	Instructions         string             `json:"instructions,omitempty"`
	ID                   string             `json:"id"`
	InitialInputID       string             `json:"initialInputId"`
	ResumeRequestID      string             `json:"resumeRequestId,omitempty"`
	Objective            string             `json:"objective"`
	Revision             uint64             `json:"revision"`
	Status               GoalStatus         `json:"status"`
	Phase                GoalPhase          `json:"phase,omitempty"`
	Wait                 *GoalWait          `json:"wait,omitempty"`
	RetryAttempts        int                `json:"retryAttempts,omitempty"`
	InvalidVerifications int                `json:"invalidVerifications,omitempty"`
	LastProgressAt       *time.Time         `json:"lastProgressAt,omitempty"`
	LastProgress         string             `json:"lastProgress,omitempty"`
	Iteration            int                `json:"iteration"`
	TokensUsed           int64              `json:"tokensUsed"`
	UnknownUsageCount    int                `json:"unknownUsageCount"`
	TimeUsedMS           int64              `json:"timeUsedMs"`
	ActiveSince          *time.Time         `json:"activeSince,omitempty"`
	LastSeenAt           time.Time          `json:"lastSeenAt"`
	Reason               string             `json:"reason,omitempty"`
	NextAction           string             `json:"nextAction,omitempty"`
	Verifications        []GoalVerification `json:"verifications"`
	CreatedAt            time.Time          `json:"createdAt"`
	UpdatedAt            time.Time          `json:"updatedAt"`
}

func (g *SessionGoal) Clone() *SessionGoal {
	if g == nil {
		return nil
	}
	result := *g
	result.ActiveSince = copyPointer(g.ActiveSince)
	result.LastProgressAt = copyPointer(g.LastProgressAt)
	result.Wait = copyPointer(g.Wait)
	if result.Wait != nil {
		result.Wait.RetryAt = copyPointer(g.Wait.RetryAt)
	}
	result.Verifications = slices.Clone(g.Verifications)
	return &result
}

func (g *SessionGoal) Running() bool {
	return g != nil && g.Status == GoalActive && (g.Phase == GoalWorking || g.Phase == GoalVerifying)
}
