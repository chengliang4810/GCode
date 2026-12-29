package projection

import (
	"errors"
	"testing"

	"gcode/internal/contracts"
)

func foldFixture() contracts.Snapshot {
	return contracts.Snapshot{
		Revision: 10,
		Files:    []contracts.File{{ID: "f1", Path: "a.go"}},
		Sessions: []contracts.Session{{ID: "s1", Title: "Held"}},
	}
}

// 完整快照整份替换：没有被省略标志点名的集合按帧里的值走。
func TestFoldEventFullSnapshotReplacesEverything(t *testing.T) {
	held := foldFixture()
	next, changed, err := FoldEvent(held, contracts.Event{Snapshot: &contracts.Snapshot{
		Revision: 11,
		Sessions: []contracts.Session{{ID: "s2", Title: "New"}},
	}})
	if err != nil || !changed {
		t.Fatalf("fold = %v, %v", changed, err)
	}
	if next.Revision != 11 || len(next.Sessions) != 1 || next.Sessions[0].ID != "s2" {
		t.Fatalf("snapshot did not replace the state: %+v", next)
	}
	if next.Files != nil {
		t.Fatalf("a complete snapshot kept held collections: %+v", next)
	}
}

// 部分投影：宿主声明没变的集合沿用订阅者手里的值，不能读成“清空”。
func TestFoldEventSectionsReplaceOnlyNamedCollections(t *testing.T) {
	held := foldFixture()
	update := SelectSections(contracts.Snapshot{Revision: 11, Automations: []contracts.Automation{{ID: "new"}}}, []contracts.Domain{contracts.DomainSessions, contracts.DomainAutomations}, nil)
	next, changed, err := FoldEvent(held, contracts.Event{Update: update})
	if err != nil || !changed {
		t.Fatalf("fold=%v err=%v", changed, err)
	}
	if len(next.Files) != 1 || next.Files[0].ID != "f1" {
		t.Fatalf("files were cleared: %+v", next.Files)
	}
	if len(next.Automations) != 1 || next.Automations[0].ID != "new" || len(next.Sessions) > 0 {
		t.Fatalf("named collections were not replaced: %+v", next)
	}
}

func TestFoldEventIgnoresFramesWithoutState(t *testing.T) {
	held := foldFixture()
	next, changed, err := FoldEvent(held, contracts.Event{Kind: "message.delta", Text: "hi"})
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
	held := contracts.Snapshot{
		Revision: 10,
		Sessions: []contracts.Session{{ID: "s1", Title: "Held"}},
		Messages: map[string][]contracts.Message{"s1": {{ID: "m1", SessionID: "s1", Blocks: []contracts.Block{{ID: "m1-text", Kind: "text", Text: "kept"}}}}},
	}
	retained, _, err := FoldEvent(held, contracts.Event{
		MessagesUnchanged: true,
		Snapshot:          &contracts.Snapshot{Revision: 11, Sessions: []contracts.Session{{ID: "s1", Title: "Held"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(retained.Messages["s1"]) != 1 || retained.Messages["s1"][0].ID != "m1" {
		t.Fatalf("a frame that carried no bodies cleared them: %+v", retained.Messages)
	}
	cleared, _, err := FoldEvent(held, contracts.Event{Snapshot: &contracts.Snapshot{Revision: 11, Messages: map[string][]contracts.Message{}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.Messages) != 0 {
		t.Fatalf("a complete snapshot kept bodies it no longer carried: %+v", cleared.Messages)
	}
}

func TestFoldEventRejectsConflictingStateShapes(t *testing.T) {
	held := contracts.Snapshot{
		Revision: 10,
		Sessions: []contracts.Session{{ID: "s1", Title: "Held"}},
	}
	update := SelectSections(contracts.Snapshot{Revision: 11}, nil, nil)
	next, changed, err := FoldEvent(held, contracts.Event{
		Snapshot: &contracts.Snapshot{Revision: 11, Sessions: []contracts.Session{{ID: "s2", Title: "contracts.Snapshot"}}},
		Update:   update,
	})
	if !errors.Is(err, ErrConflictingEventShapes) || changed {
		t.Fatalf("conflicting state shapes = changed %v, err %v; want ErrConflictingEventShapes", changed, err)
	}
	if next.Revision != held.Revision || len(next.Sessions) != 1 || next.Sessions[0].ID != "s1" {
		t.Fatalf("a rejected conflicting frame changed held state: %+v", next)
	}
}

func TestFoldEventPrunesBodiesForSessionsMissingFromSnapshot(t *testing.T) {
	held := contracts.Snapshot{
		Revision: 10,
		Sessions: []contracts.Session{{ID: "kept"}, {ID: "deleted"}},
		Messages: map[string][]contracts.Message{
			"kept":    {{ID: "kept-message", SessionID: "kept"}},
			"deleted": {{ID: "deleted-message", SessionID: "deleted"}},
		},
	}
	next, changed, err := FoldEvent(held, contracts.Event{
		MessagesUnchanged: true,
		Snapshot: &contracts.Snapshot{
			Revision: 11,
			Sessions: []contracts.Session{{ID: "kept"}},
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
