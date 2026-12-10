package contracts

import (
	"encoding/json"
	"errors"
	"testing"
)

func foldFixture() Snapshot {
	return Snapshot{
		Revision:       10,
		Files:          []File{{ID: "f1", Path: "a.go"}},
		WorkflowRuns:   []WorkflowRun{{ID: "wr1", Name: "build"}},
		AutomationRuns: []AutomationRun{{ID: "ar1", AutomationID: "a1"}},
		Sessions:       []Session{{ID: "s1", Title: "Held"}},
	}
}

// 完整快照整份替换：没有被省略标志点名的集合按帧里的值走。
func TestFoldEventFullSnapshotReplacesEverything(t *testing.T) {
	held := foldFixture()
	next, changed, err := FoldEvent(held, Event{Snapshot: &Snapshot{
		Revision: 11,
		Sessions: []Session{{ID: "s2", Title: "New"}},
	}})
	if err != nil || !changed {
		t.Fatalf("fold = %v, %v", changed, err)
	}
	if next.Revision != 11 || len(next.Sessions) != 1 || next.Sessions[0].ID != "s2" {
		t.Fatalf("snapshot did not replace the state: %+v", next)
	}
	if next.Files != nil || next.WorkflowRuns != nil || next.AutomationRuns != nil {
		t.Fatalf("a complete snapshot kept held collections: %+v", next)
	}
}

// 部分投影：宿主声明没变的集合沿用订阅者手里的值，不能读成“清空”。
func TestFoldEventPartialSnapshotRetainsDeclaredCollections(t *testing.T) {
	held := foldFixture()
	next, changed, err := FoldEvent(held, Event{
		FilesUnchanged:          true,
		WorkflowRunsUnchanged:   true,
		AutomationRunsUnchanged: true,
		Snapshot:                &Snapshot{Revision: 11, Sessions: []Session{{ID: "s2"}}},
	})
	if err != nil || !changed {
		t.Fatalf("fold = %v, %v", changed, err)
	}
	if len(next.Files) != 1 || next.Files[0].ID != "f1" {
		t.Fatalf("files were cleared: %+v", next.Files)
	}
	if len(next.WorkflowRuns) != 1 || next.WorkflowRuns[0].ID != "wr1" {
		t.Fatalf("workflow runs were cleared: %+v", next.WorkflowRuns)
	}
	if len(next.AutomationRuns) != 1 || next.AutomationRuns[0].ID != "ar1" {
		t.Fatalf("automation runs were cleared: %+v", next.AutomationRuns)
	}
	if len(next.Sessions) != 1 || next.Sessions[0].ID != "s2" {
		t.Fatalf("the named section was not replaced: %+v", next.Sessions)
	}
}

// 逐集合独立：只声明文件的帧只能保留文件，其余集合仍按帧里的值走。
func TestFoldEventPartialSnapshotIsPerCollection(t *testing.T) {
	held := foldFixture()
	next, _, err := FoldEvent(held, Event{
		FilesUnchanged: true,
		Snapshot: &Snapshot{
			Revision:     11,
			WorkflowRuns: []WorkflowRun{{ID: "wr2"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Files) != 1 || next.Files[0].ID != "f1" {
		t.Fatalf("files were cleared: %+v", next.Files)
	}
	if len(next.WorkflowRuns) != 1 || next.WorkflowRuns[0].ID != "wr2" {
		t.Fatalf("workflow runs were not replaced: %+v", next.WorkflowRuns)
	}
	if next.AutomationRuns != nil {
		t.Fatalf("an undeclared collection survived: %+v", next.AutomationRuns)
	}
}

// 补丁在副本上合并，成功才前进 revision。
func TestFoldEventPatchMergesAndAdvancesRevision(t *testing.T) {
	held := foldFixture()
	sessions, _ := json.Marshal([]Session{{ID: "s9", Title: "Patched"}})
	next, changed, err := FoldEvent(held, Event{Patch: &PatchSet{
		Revision: 11,
		Domains:  []DomainPatch{{Domain: DomainSessions, Value: sessions}},
	}})
	if err != nil || !changed {
		t.Fatalf("fold = %v, %v", changed, err)
	}
	if next.Revision != 11 || len(next.Sessions) != 1 || next.Sessions[0].ID != "s9" {
		t.Fatalf("patch was not applied: %+v", next)
	}
	if held.Revision != 10 || held.Sessions[0].ID != "s1" {
		t.Fatalf("fold mutated the held state: %+v", held)
	}
	if len(next.Files) != 1 || next.Files[0].ID != "f1" {
		t.Fatalf("patch cleared an unnamed collection: %+v", next.Files)
	}
}

// 重连重放同一帧不是错误：返回原状态且不报告变化。
func TestFoldEventStalePatchIsNoChange(t *testing.T) {
	held := foldFixture()
	next, changed, err := FoldEvent(held, Event{Patch: &PatchSet{Revision: 10}})
	if err != nil || changed {
		t.Fatalf("stale fold = %v, %v", changed, err)
	}
	if next.Revision != 10 || len(next.Sessions) != 1 || next.Sessions[0].ID != "s1" {
		t.Fatalf("stale patch changed state: %+v", next)
	}
}

// 未知域整帧拒绝，已认识的域也不许落一半。
func TestFoldEventUnknownDomainKeepsHeldState(t *testing.T) {
	held := foldFixture()
	sessions, _ := json.Marshal([]Session{{ID: "s9"}})
	next, changed, err := FoldEvent(held, Event{Patch: &PatchSet{
		Revision: 11,
		Domains: []DomainPatch{
			{Domain: DomainSessions, Value: sessions},
			{Domain: "not-a-section", Value: json.RawMessage(`[]`)},
		},
	}})
	if !errors.Is(err, ErrUnknownDomain) || changed {
		t.Fatalf("unknown domain = %v, %v", changed, err)
	}
	if next.Revision != 10 || next.Sessions[0].ID != "s1" {
		t.Fatalf("a rejected patch changed state: %+v", next)
	}
}

// 不描述整份状态的帧（流式增量、回执、通知）不改镜像。
func TestFoldEventIgnoresFramesWithoutState(t *testing.T) {
	held := foldFixture()
	next, changed, err := FoldEvent(held, Event{Kind: "message.delta", Text: "hi"})
	if err != nil || changed {
		t.Fatalf("fold = %v, %v", changed, err)
	}
	if next.Revision != held.Revision || len(next.Sessions) != 1 {
		t.Fatalf("a non-state frame changed state: %+v", next)
	}
}

// 会话正文：帧声明"没带"时保留已持有的正文，声明为空才是真的没有消息。
// 手机上这两个形状必须分开——把"没带"读成"清空"，对话页就会在宿主发来整份
// 快照的那一刻变成空白（docs/contracts.md，帧折叠）。
func TestFoldEventSnapshotMessagesFollowTheDeclaredShape(t *testing.T) {
	held := Snapshot{
		Revision: 10,
		Sessions: []Session{{ID: "s1", Title: "Held"}},
		Messages: map[string][]Message{"s1": {{ID: "m1", SessionID: "s1", Blocks: []Block{{ID: "m1-text", Kind: "text", Text: "kept"}}}}},
	}
	retained, _, err := FoldEvent(held, Event{
		MessagesUnchanged: true,
		Snapshot:          &Snapshot{Revision: 11, Sessions: []Session{{ID: "s1", Title: "Held"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(retained.Messages["s1"]) != 1 || retained.Messages["s1"][0].ID != "m1" {
		t.Fatalf("a frame that carried no bodies cleared them: %+v", retained.Messages)
	}
	cleared, _, err := FoldEvent(held, Event{Snapshot: &Snapshot{Revision: 11, Messages: map[string][]Message{}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.Messages) != 0 {
		t.Fatalf("a complete snapshot kept bodies it no longer carried: %+v", cleared.Messages)
	}
}

func TestFoldEventRejectsConflictingStateShapes(t *testing.T) {
	held := Snapshot{
		Revision: 10,
		Sessions: []Session{{ID: "s1", Title: "Held"}},
	}
	patch := PatchSet{Revision: 11}
	next, changed, err := FoldEvent(held, Event{
		Snapshot: &Snapshot{Revision: 11, Sessions: []Session{{ID: "s2", Title: "Snapshot"}}},
		Patch:    &patch,
	})
	if !errors.Is(err, ErrConflictingEventShapes) || changed {
		t.Fatalf("conflicting state shapes = changed %v, err %v; want ErrConflictingEventShapes", changed, err)
	}
	if next.Revision != held.Revision || len(next.Sessions) != 1 || next.Sessions[0].ID != "s1" {
		t.Fatalf("a rejected conflicting frame changed held state: %+v", next)
	}
}

func TestFoldEventPrunesBodiesForSessionsMissingFromSnapshot(t *testing.T) {
	held := Snapshot{
		Revision: 10,
		Sessions: []Session{{ID: "kept"}, {ID: "deleted"}},
		Messages: map[string][]Message{
			"kept":    {{ID: "kept-message", SessionID: "kept"}},
			"deleted": {{ID: "deleted-message", SessionID: "deleted"}},
		},
	}
	next, changed, err := FoldEvent(held, Event{
		MessagesUnchanged: true,
		Snapshot: &Snapshot{
			Revision: 11,
			Sessions: []Session{{ID: "kept"}},
		},
	})
	if err != nil || !changed {
		t.Fatalf("fold = changed %v, err %v", changed, err)
	}
	if _, ok := next.Messages["deleted"]; ok {
		t.Fatalf("deleted session body survived a recovery snapshot: %+v", next.Messages)
	}
	if len(next.Messages["kept"]) != 1 || next.Messages["kept"][0].ID != "kept-message" {
		t.Fatalf("kept session body changed: %+v", next.Messages)
	}
	if _, ok := held.Messages["deleted"]; !ok {
		t.Fatal("fold mutated the held message map while pruning the next state")
	}
}
