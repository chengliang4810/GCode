package contracts

import (
	"strings"
	"testing"
	"time"
)

func TestGoalEditValidationAndClone(t *testing.T) {
	command := UpdateGoal{Action: GoalEdit, SessionID: "session", ID: "goal",
		GoalEdit: &GoalEditInput{Objective: "Edited objective", ExpectedRevision: 7, TokenBudget: new(int64(4000))}}
	if err := command.Validate(); err != nil {
		t.Fatal(err)
	}
	cloned := command.Freeze().(UpdateGoal)
	*cloned.GoalEdit.TokenBudget = 1
	cloned.GoalEdit.Objective = "changed by worker"
	if command.GoalEdit.Objective != "Edited objective" || *command.GoalEdit.TokenBudget != 4000 {
		t.Fatal("goal edit clone shares worker state")
	}
	for _, input := range []GoalEditInput{
		{Objective: " ", ExpectedRevision: 7}, {Objective: ""},
		{Objective: strings.Repeat("x", 4001), ExpectedRevision: 7},
	} {
		command.GoalEdit = &input
		if command.Validate() == nil {
			t.Fatal("invalid goal edit accepted:", input)
		}
	}
}

func TestGoalValidationAndCloneOwnership(t *testing.T) {
	for _, input := range []GoalInput{
		{}, {Objective: "  "}, {Objective: strings.Repeat("目", 4001)},
	} {
		if err := input.Validate(); err == nil {
			t.Fatalf("accepted invalid goal: %+v", input)
		}
	}
	input := GoalInput{Objective: strings.Repeat("目", 4000)}
	if err := input.Validate(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	goal := &SessionGoal{
		Objective: "task", ActiveSince: &now,
		TokenBudget: new(int64(2100)),
	}
	snapshot := CloneSnapshot(Snapshot{Sessions: []Session{{Goal: goal}}})
	clone := snapshot.Sessions[0].Goal
	*clone.ActiveSince, *clone.TokenBudget = now.Add(time.Hour), 1300
	if !goal.ActiveSince.Equal(now) || *goal.TokenBudget != 2100 {
		t.Fatal("snapshot shares mutable authoritative goal state")
	}
	input.References = []PromptReference{{ID: "original"}}
	command := (UpdateGoal{Action: GoalSet, SessionID: "session", Goal: &input}).Clone()
	command.Goal.References[0].ID = "worker"
	if input.References[0].ID != "original" {
		t.Fatal("goal command retained caller-owned reference")
	}
}
