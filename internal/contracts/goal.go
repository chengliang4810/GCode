package contracts

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type GoalStatus string

const (
	GoalActive        GoalStatus = "active"
	GoalPaused        GoalStatus = "paused"
	GoalBlocked       GoalStatus = "blocked"
	GoalUsageLimited  GoalStatus = "usage_limited"
	GoalBudgetLimited GoalStatus = "budget_limited"
	GoalComplete      GoalStatus = "complete"
)

type GoalInput struct {
	InputText   string            `json:"inputText,omitempty"`
	References  []PromptReference `json:"references,omitempty"`
	Objective   string            `json:"objective"`
	TokenBudget *int64            `json:"tokenBudget,omitempty"`
}

type GoalEditInput struct {
	Objective        string `json:"objective"`
	TokenBudget      *int64 `json:"tokenBudget,omitempty"`
	ExpectedRevision uint64 `json:"expectedRevision"`
}

func (g GoalEditInput) Validate() error {
	return (GoalInput{Objective: g.Objective, TokenBudget: g.TokenBudget}).Validate()
}

func (g GoalInput) Validate() error {
	if g.TokenBudget != nil && *g.TokenBudget <= 0 {
		return errors.New("goal token budget must be positive")
	}
	objective := strings.TrimSpace(g.Objective)
	if objective == "" || utf8.RuneCountInString(objective) > 4000 {
		return errors.New("goal objective must contain 1 to 4000 characters")
	}
	return nil
}

type SessionGoal struct {
	ID                string     `json:"id"`
	InitialInputID    string     `json:"initialInputId"`
	Objective         string     `json:"objective"`
	TokenBudget       *int64     `json:"tokenBudget,omitempty"`
	Revision          uint64     `json:"revision"`
	Status            GoalStatus `json:"status"`
	TokensUsed        int64      `json:"tokensUsed"`
	UnknownUsageCount int        `json:"unknownUsageCount"`
	TimeUsedMS        int64      `json:"timeUsedMs"`
	ActiveSince       *time.Time `json:"activeSince,omitempty"`
	LastSeenAt        time.Time  `json:"lastSeenAt"`
	Reason            string     `json:"reason,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

func (g *SessionGoal) Clone() *SessionGoal {
	if g == nil {
		return nil
	}
	result := *g
	result.ActiveSince = copyPointer(g.ActiveSince)
	result.TokenBudget = copyPointer(g.TokenBudget)
	return &result
}

func (g *SessionGoal) Running() bool {
	return g != nil && g.Status == GoalActive
}

func ParseGoalBudget(text string) (*int64, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, true
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil || value <= 0 {
		return nil, false
	}
	return &value, true
}

func (g *SessionGoal) ResumesOnEdit(budget *int64) bool {
	return g != nil && (g.Status == GoalComplete || g.Status == GoalBudgetLimited) && (budget == nil || *budget > g.TokensUsed)
}
