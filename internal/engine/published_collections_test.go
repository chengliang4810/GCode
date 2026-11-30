package engine

import (
	"testing"

	"gcode/internal/contracts"
)

func TestBackpressureSnapshotRemembersDeliveredCollectionGeneration(t *testing.T) {
	ch := make(chan contracts.Event, 1)
	core := &Engine{state: contracts.Snapshot{Files: []contracts.File{{ID: "file", Content: "old"}}}, subs: map[uint64]chan contracts.Event{1: ch}}
	core.publishLocked(contracts.Event{Kind: "state.changed"})
	<-ch
	core.state.Files[0].Content = "new"
	core.publishLocked(contracts.Event{Kind: "message.delta", Text: "fill queue"})
	core.publishLocked(contracts.Event{Kind: "message.delta", Text: "force recovery"})
	recovered := <-ch
	if recovered.Snapshot == nil || recovered.Snapshot.Files[0].Content != "new" {
		t.Fatal("recovery did not deliver current content")
	}
	core.state.Files[0].Content = "old"
	core.publishLocked(contracts.Event{Kind: "state.changed"})
	changed := <-ch
	if changed.FilesUnchanged || changed.Snapshot == nil || len(changed.Snapshot.Files) != 1 || changed.Snapshot.Files[0].Content != "old" {
		t.Fatal("a post-recovery change was omitted using a stale generation")
	}
}

func TestPublishedCollectionsAreOmittedOnlyAfterOwnedDelivery(t *testing.T) {
	ch := make(chan contracts.Event, 1)
	core := &Engine{state: contracts.Snapshot{
		Files:          []contracts.File{{ID: "file", Path: "first.txt"}},
		WorkflowRuns:   []contracts.WorkflowRun{{ID: "wf", Actors: []contracts.WorkflowActor{{ID: "actor", Status: "running"}}}},
		AutomationRuns: []contracts.AutomationRun{{ID: "auto", Status: "running"}},
	}, subs: map[uint64]chan contracts.Event{1: ch}}
	publish := func() contracts.Event { core.publishLocked(contracts.Event{Kind: "state.changed"}); return <-ch }
	first := publish()
	if first.FilesUnchanged || first.WorkflowRunsUnchanged || first.AutomationRunsUnchanged || len(first.Snapshot.Files) != 1 {
		t.Fatal("first delivery was incomplete")
	}
	first.Snapshot.Files[0].Path = "subscriber mutation"
	first.Snapshot.WorkflowRuns[0].Actors[0].Status = "subscriber mutation"
	second := publish()
	if !second.FilesUnchanged || !second.WorkflowRunsUnchanged || !second.AutomationRunsUnchanged || second.Snapshot.Files != nil || second.Snapshot.WorkflowRuns != nil || second.Snapshot.AutomationRuns != nil {
		t.Fatal("unchanged collections were copied again")
	}
	core.state.Files[0].Path = "renamed.txt"
	core.state.WorkflowRuns[0].Actors[0].Status = "done"
	core.state.AutomationRuns[0].Status = "completed"
	changed := publish()
	if changed.FilesUnchanged || changed.WorkflowRunsUnchanged || changed.AutomationRunsUnchanged || changed.Snapshot.Files[0].Path != "renamed.txt" || changed.Snapshot.WorkflowRuns[0].Actors[0].Status != "done" {
		t.Fatal("same-length or nested changes were omitted")
	}
	core.state.Files = nil
	core.state.WorkflowRuns = nil
	core.state.AutomationRuns = nil
	removed := publish()
	if removed.FilesUnchanged || removed.WorkflowRunsUnchanged || removed.AutomationRunsUnchanged {
		t.Fatal("collection removal was mistaken for no change")
	}
	core.publishLocked(contracts.Event{Kind: "state.changed"})
	core.publishLocked(contracts.Event{Kind: "state.changed"})
	recovery := <-ch
	if recovery.Kind != "snapshot" || recovery.FilesUnchanged || recovery.WorkflowRunsUnchanged || recovery.AutomationRunsUnchanged {
		t.Fatal("backpressure recovery retained partial fields")
	}
}
