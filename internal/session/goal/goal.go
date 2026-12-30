package goal

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func New(id string, input contracts.GoalInput, now time.Time) *contracts.SessionGoal {
	return &contracts.SessionGoal{
		ID: id, Objective: strings.TrimSpace(input.Objective), Revision: 1,
		Status: contracts.GoalActive, CreatedAt: now, UpdatedAt: now, LastSeenAt: now,
	}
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
}

//go:embed active.md
var activeGoal string

func Instructions(g *contracts.SessionGoal) string {
	if !g.Running() {
		return ""
	}
	objective, _ := json.Marshal(g.Objective)
	return fmt.Sprintf(strings.TrimSpace(activeGoal), objective)
}

func Result(threadID string, g *contracts.SessionGoal, now time.Time) (model.ToolOutput, error) {
	result := map[string]any{"goal": nil}
	if g != nil {
		snapshot := g.Clone()
		Settle(snapshot, now)
		value := map[string]any{
			"threadId": threadID, "objective": g.Objective, "status": g.Status,
			"tokensUsed": g.TokensUsed, "timeUsedSeconds": snapshot.TimeUsedMS / 1000,
			"createdAt": g.CreatedAt.Unix(), "updatedAt": g.UpdatedAt.Unix(),
		}
		result["goal"] = value
	}
	data, err := json.Marshal(result)
	return model.ToolOutput{Text: string(data), Data: g.Clone()}, err
}
