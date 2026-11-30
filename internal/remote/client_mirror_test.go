package remote

import (
	"encoding/json"
	"errors"
	"testing"

	"gcode/internal/contracts"
)

// 宿主会按订阅者省略没变的集合；镜像必须与桌面应用器同一条折叠规则，
// 否则远程客户端会把“没变”读成“清空”。
func TestClientMirrorRetainsCollectionsMarkedUnchanged(t *testing.T) {
	var client Client
	full := contracts.Snapshot{
		Revision:       1,
		Files:          []contracts.File{{ID: "f1", Path: "a.go"}},
		WorkflowRuns:   []contracts.WorkflowRun{{ID: "wr1", Name: "build"}},
		AutomationRuns: []contracts.AutomationRun{{ID: "ar1", AutomationID: "a1"}},
		Sessions:       []contracts.Session{{ID: "s1"}},
	}
	if err := client.adoptFrame(contracts.Event{Snapshot: &full}); err != nil {
		t.Fatal(err)
	}
	partial := contracts.Snapshot{Revision: 2, Sessions: []contracts.Session{{ID: "s1", Title: "Renamed"}}}
	err := client.adoptFrame(contracts.Event{
		FilesUnchanged:          true,
		WorkflowRunsUnchanged:   true,
		AutomationRunsUnchanged: true,
		Snapshot:                &partial,
	})
	if err != nil {
		t.Fatal(err)
	}
	state := client.LocalSnapshot()
	if state.Revision != 2 || len(state.Sessions) != 1 || state.Sessions[0].Title != "Renamed" {
		t.Fatalf("partial snapshot did not land: %+v", state)
	}
	if len(state.Files) != 1 || state.Files[0].ID != "f1" {
		t.Fatalf("files were read as cleared: %+v", state.Files)
	}
	if len(state.WorkflowRuns) != 1 || state.WorkflowRuns[0].ID != "wr1" {
		t.Fatalf("workflow runs were read as cleared: %+v", state.WorkflowRuns)
	}
	if len(state.AutomationRuns) != 1 || state.AutomationRuns[0].ID != "ar1" {
		t.Fatalf("automation runs were read as cleared: %+v", state.AutomationRuns)
	}
}

// 完整快照仍然整份替换：保留只发生在宿主显式声明的那一刻。
func TestClientMirrorCompleteSnapshotClearsCollections(t *testing.T) {
	var client Client
	if err := client.adoptFrame(contracts.Event{Snapshot: &contracts.Snapshot{
		Revision: 1,
		Files:    []contracts.File{{ID: "f1"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := client.adoptFrame(contracts.Event{Snapshot: &contracts.Snapshot{Revision: 2}}); err != nil {
		t.Fatal(err)
	}
	if state := client.LocalSnapshot(); state.Files != nil {
		t.Fatalf("complete snapshot kept files: %+v", state.Files)
	}
}

// 补丁在镜像上合并；重放同一帧不报错也不改状态。
func TestClientMirrorAppliesPatchesAndToleratesReplay(t *testing.T) {
	var client Client
	if err := client.adoptFrame(contracts.Event{Snapshot: &contracts.Snapshot{Revision: 1}}); err != nil {
		t.Fatal(err)
	}
	sessions, _ := json.Marshal([]contracts.Session{{ID: "s1", Title: "First"}})
	patch := contracts.PatchSet{Revision: 2, Domains: []contracts.DomainPatch{{Domain: contracts.DomainSessions, Value: sessions}}}
	if err := client.adoptFrame(contracts.Event{Patch: &patch}); err != nil {
		t.Fatal(err)
	}
	if err := client.adoptFrame(contracts.Event{Patch: &patch}); err != nil {
		t.Fatalf("replayed patch = %v", err)
	}
	state := client.LocalSnapshot()
	if state.Revision != 2 || len(state.Sessions) != 1 || state.Sessions[0].Title != "First" {
		t.Fatalf("patch mirror = %+v", state)
	}
}

// 未知域必须整帧拒绝，镜像保持原样。
func TestClientMirrorRejectsUnknownDomain(t *testing.T) {
	var client Client
	if err := client.adoptFrame(contracts.Event{Snapshot: &contracts.Snapshot{Revision: 1}}); err != nil {
		t.Fatal(err)
	}
	err := client.adoptFrame(contracts.Event{Patch: &contracts.PatchSet{
		Revision: 2,
		Domains:  []contracts.DomainPatch{{Domain: "not-a-section", Value: json.RawMessage(`[]`)}},
	}})
	if !errors.Is(err, contracts.ErrUnknownDomain) {
		t.Fatalf("unknown domain = %v", err)
	}
	if state := client.LocalSnapshot(); state.Revision != 1 {
		t.Fatalf("rejected patch advanced the mirror: %+v", state)
	}
}
