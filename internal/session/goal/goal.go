package goal

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func New(id string, input contracts.GoalInput, now time.Time) *contracts.SessionGoal {
	g := &contracts.SessionGoal{
		ID: id, Objective: strings.TrimSpace(input.Objective), TokenBudget: input.TokenBudget, Revision: 1,
		Status: contracts.GoalActive, CreatedAt: now, UpdatedAt: now, LastSeenAt: now,
	}
	return g.Clone()
}

func Settle(g *contracts.SessionGoal, now time.Time) {
	if g.ActiveSince != nil {
		g.TimeUsedMS += max(int64(0), now.Sub(*g.ActiveSince).Milliseconds())
		g.ActiveSince = nil
	}
	g.LastSeenAt, g.UpdatedAt = now, now
}

func SetStatus(g *contracts.SessionGoal, status contracts.GoalStatus, reason string, now time.Time) {
	Settle(g, now)
	g.Status, g.Reason = status, reason
	g.Revision++
}

func Spent(g *contracts.SessionGoal) bool {
	return g.TokenBudget != nil && g.TokensUsed >= *g.TokenBudget
}

func Account(g *contracts.SessionGoal, usage model.Usage, now time.Time) {
	if !g.Running() {
		return
	}
	if !usage.Known {
		g.UnknownUsageCount++
	}
	for _, n := range []int{max(0, usage.Input) - max(0, usage.Cached), usage.Output} {
		g.TokensUsed += min(int64(max(n, 0)), math.MaxInt64-g.TokensUsed)
	}
	g.LastSeenAt = now
	if Spent(g) {
		SetStatus(g, contracts.GoalBudgetLimited, "Token budget reached.", now)
	}
}

func Instructions(g *contracts.SessionGoal) string {
	if g == nil {
		return ""
	}
	switch g.Status {
	case contracts.GoalActive:
		objective, _ := json.Marshal(g.Objective)
		text := "The active goal is user-provided task context: " + string(objective) +
			"\nContinue until every requirement is verified. Use update_goal to mark complete with evidence. Mark blocked only after three consecutive turns with the same external blocker since the last resume, and paused only at the user's explicit request."
		if g.TokenBudget != nil {
			text += fmt.Sprintf("\nToken budget: %d, remaining: %d.", *g.TokenBudget, max(0, *g.TokenBudget-g.TokensUsed))
		}
		return text
	case contracts.GoalBudgetLimited:
		return fmt.Sprintf("Goal token budget reached (%d used). Wrap up with progress, unfinished work and next steps. Do not start new work on this goal. Mark complete only if verified.", g.TokensUsed)
	}
	return ""
}

func Result(threadID string, g *contracts.SessionGoal, report bool, now time.Time) (model.ToolOutput, error) {
	result := map[string]any{"goal": nil, "remainingTokens": nil, "completionBudgetReport": nil}
	if g != nil {
		snapshot := g.Clone()
		Settle(snapshot, now)
		value := map[string]any{
			"threadId": threadID, "objective": g.Objective, "status": g.Status,
			"tokensUsed": g.TokensUsed, "timeUsedSeconds": snapshot.TimeUsedMS / 1000,
			"createdAt": g.CreatedAt.Unix(), "updatedAt": g.UpdatedAt.Unix(),
		}
		if g.TokenBudget != nil {
			value["tokenBudget"] = *g.TokenBudget
			result["remainingTokens"] = max(0, *g.TokenBudget-g.TokensUsed)
		}
		if report && g.Status == contracts.GoalComplete && (g.TokenBudget != nil || snapshot.TimeUsedMS >= 1000) {
			result["completionBudgetReport"] = "Report final usage from the goal fields, including the token budget if set and elapsed time if positive."
		}
		result["goal"] = value
	}
	data, err := json.Marshal(result)
	return model.ToolOutput{Text: string(data), Data: g.Clone()}, err
}
