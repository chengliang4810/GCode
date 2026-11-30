package engine

import (
	"testing"

	"gcode/internal/contracts"
)

// 实例会话的标题就是实例的名字：修订脚本改了名字之后，标题跟着改，
// 不会停在旧名字或旧占位。空名字（只可能来自那条规则之前的记录）不得
// 把已经修正的标题改回去。
func TestWorkflowActorSessionKeepsTheTitleOnTheInstanceName(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	root := core.storage.ActiveRootID()

	core.mu.Lock()
	actorSession, err := core.newSessionLocked("", "Workflow actor", root)
	if err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	actorSession.Title = "Workflow actor"
	core.state.WorkflowRuns = []contracts.WorkflowRun{{
		ID: "run-1", SessionID: "", Status: contracts.WorkflowStatusRunning,
	}}
	core.mu.Unlock()

	session, err := core.workflowActorSession("run-1", contracts.WorkflowActor{
		ID: "actor-1", PhaseID: "phase-1", Name: "Review", SessionID: actorSession.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if session.Title != "Review" {
		t.Fatalf("the session title follows the instance name: %q", session.Title)
	}
	session, err = core.workflowActorSession("run-1", contracts.WorkflowActor{
		ID: "actor-1", PhaseID: "phase-1", SessionID: actorSession.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if session.Title != "Review" {
		t.Fatalf("an empty name must not roll the title back: %q", session.Title)
	}
}
