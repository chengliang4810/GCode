package engine

import (
	"net/http"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestWorkflowRunReadersOwnNestedSlices(t *testing.T) {
	core := &Engine{state: contracts.Snapshot{WorkflowRuns: []contracts.WorkflowRun{{ID: "run", Actors: []contracts.WorkflowActor{{ID: "actor", Status: "running"}}, Phases: []contracts.WorkflowPhase{{ID: "phase", Status: "running"}}, Artifacts: []contracts.WorkflowArtifact{{Content: "original"}}}}}}
	view, ok := core.workflowRunView("run")
	if !ok {
		t.Fatal("view missing")
	}
	list := core.workflowRunList()
	core.mu.Lock()
	core.state.WorkflowRuns[0].Actors[0].Status = "done"
	core.state.WorkflowRuns[0].Phases[0].Status = "done"
	core.state.WorkflowRuns[0].Artifacts[0].Content = "changed"
	core.mu.Unlock()
	for _, run := range []contracts.WorkflowRun{view, list[0]} {
		if run.Actors[0].Status != "running" || run.Phases[0].Status != "running" || run.Artifacts[0].Content != "original" {
			t.Fatal("returned view changed with the engine's mutable slices")
		}
	}
}

func TestWorkflowStopCancelsActorAndPreservesStoppedState(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		started <- struct{}{}
		select {
		case <-r.Context().Done():
			return
		case <-release:
		}
		goalResponse(w, model.Chat, "late reply", nil, true)
	}))
	defer close(release)
	if err := core.Execute(t.Context(), contracts.Command{Kind: "workflow.run", Workflow: &contracts.WorkflowCommand{Run: &contracts.WorkflowRunRequest{Name: "Stop probe", Program: workflowTestProgram(), ModelID: "goal/model", Concurrency: 1}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("actor never started")
	}
	core.mu.Lock()
	runID := core.state.WorkflowRuns[0].ID
	task := core.workflowTasks[runID]
	actorSessionID := core.state.WorkflowRuns[0].Actors[0].SessionID
	active := core.runs[actorSessionID]
	core.mu.Unlock()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "workflow.stop", Workflow: &contracts.WorkflowCommand{RunID: runID}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-task.done:
	case <-time.After(5 * time.Second):
		t.Fatal("scheduler did not stop")
	}
	select {
	case <-active.done:
	case <-time.After(5 * time.Second):
		t.Fatal("accepted model run was not canceled")
	}
	view, ok := core.workflowRunView(runID)
	if !ok || view.Status != contracts.WorkflowStatusStopped || view.Actors[0].Status != contracts.WorkflowActorPending || view.Phases[0].Status != contracts.WorkflowPhasePending {
		t.Fatalf("late actor settlement overwrote stop: %+v", view)
	}
}

func TestWorkflowSaveIsUniquePerProjectAndRejectsCrossProjectID(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	save := contracts.WorkflowDefinitionSave{Name: "same-name", Scope: "project", ProjectID: "project-a", Program: workflowTestProgram()}
	write := func() error {
		return core.Execute(t.Context(), contracts.Command{Kind: "workflow.save", Workflow: &contracts.WorkflowCommand{Definition: &save}})
	}
	if err := write(); err != nil {
		t.Fatal(err)
	}
	if err := write(); err != nil {
		t.Fatal(err)
	}
	if len(core.state.WorkflowDefinitions) != 1 {
		t.Fatal("same project/name generated duplicate definitions")
	}
	save.ID = core.state.WorkflowDefinitions[0].ID
	if err := core.Execute(t.Context(), contracts.Command{Kind: "workflow.launch", Workflow: &contracts.WorkflowCommand{Run: &contracts.WorkflowRunRequest{DefinitionID: save.ID, ProjectID: "project-b"}}}); err == nil {
		t.Fatal("cross-project launch was accepted")
	}
	save.ProjectID = "project-b"
	if err := write(); err == nil {
		t.Fatal("cross-project ID overwrite was accepted")
	}
	if core.state.WorkflowDefinitions[0].ProjectID != "project-a" {
		t.Fatal("rejected save changed original definition")
	}
	save.ID = ""
	if err := write(); err != nil {
		t.Fatal(err)
	}
	if len(core.state.WorkflowDefinitions) != 2 {
		t.Fatal("independent project definition was not saved")
	}
}
