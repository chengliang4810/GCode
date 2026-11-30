package contracts

import (
	"testing"
	"time"
)

func TestWorkflowRunCloneOwnsTimestampPointers(t *testing.T) {
	now := time.Now()
	run := WorkflowRun{ID: "run", FinishedAt: &now, Actors: []WorkflowActor{{FinishedAt: &now}}, Questions: []WorkflowQuestion{{ResolvedAt: &now}}, Holes: []WorkflowHole{{FilledAt: &now}}}
	a := CloneWorkflowRun(run)
	b := CloneWorkflowRun(run)
	*a.FinishedAt = a.FinishedAt.Add(time.Hour)
	*a.Actors[0].FinishedAt = a.Actors[0].FinishedAt.Add(time.Hour)
	*a.Questions[0].ResolvedAt = a.Questions[0].ResolvedAt.Add(time.Hour)
	*a.Holes[0].FilledAt = a.Holes[0].FilledAt.Add(time.Hour)
	if !b.FinishedAt.Equal(now) || !run.FinishedAt.Equal(now) || !b.Actors[0].FinishedAt.Equal(now) || !b.Questions[0].ResolvedAt.Equal(now) || !b.Holes[0].FilledAt.Equal(now) {
		t.Fatal("a reader changed another run's timestamps")
	}
}
