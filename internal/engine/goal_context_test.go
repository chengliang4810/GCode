package engine

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestGoalRecoversVerifiedContextBudgetOnlyOnce(t *testing.T) {
	const id = "session"
	core := &Engine{context: map[string][]model.Message{id: {{Role: "user", Text: "original goal"}}}}
	run := &activeRun{goal: goalScope{sessionID: id, id: "goal"}}
	goal := &contracts.SessionGoal{ID: "goal", Status: contracts.GoalActive, Phase: contracts.GoalWorking}
	now := time.Now()
	err := fmt.Errorf("worker: %w", agent.ErrContextBudget)
	if !core.recoverGoalContextLocked(id, run, goal, err, now) ||
		goal.Wait == nil || goal.Wait.Kind != contracts.GoalWaitRetry || goal.Wait.RetryAt == nil {
		t.Fatal("goal did not schedule context recovery")
	}
	run.goalRebuilding = core.goalCheckpointLocked(run.goal).OverflowTokens
	if run.goalRebuilding <= 0 {
		t.Fatal("recovery was not checkpointed")
	}
	goal.Phase = contracts.GoalWorking
	goal.Wait = nil
	if !core.recoverGoalContextLocked(id, run, goal, err, now) ||
		goal.Wait == nil || goal.Wait.Kind != contracts.GoalWaitContext || goal.Wait.RetryAt != nil {
		t.Fatal("repeated failure must wait for new input or a model change")
	}
}
