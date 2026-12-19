package contracts

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func patchFixture() PatchSet {
	sessions, _ := json.Marshal([]Session{{ID: "s1", Title: "Patched"}})
	return PatchSet{
		Revision: 9,
		Sequence: 41,
		Base:     8,
		Domains:  []DomainPatch{{Domain: DomainSessions, Value: sessions}},
	}
}

// 打补丁只替换被点名的域，其他域必须保持原值。
func TestApplyPatchReplacesOnlyNamedDomains(t *testing.T) {
	snapshot := Snapshot{Revision: 8, Sessions: []Session{{ID: "s0", Title: "Old"}}, Devices: []Device{{ID: "d1"}}}
	applied, err := ApplyPatch(&snapshot, patchFixture())
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if snapshot.Revision != 9 {
		t.Fatalf("revision = %d, want 9", snapshot.Revision)
	}
	if len(snapshot.Sessions) != 1 || snapshot.Sessions[0].ID != "s1" || snapshot.Sessions[0].Title != "Patched" {
		t.Fatalf("sessions were not replaced: %+v", snapshot.Sessions)
	}
	if len(snapshot.Devices) != 1 || snapshot.Devices[0].ID != "d1" {
		t.Fatalf("an unnamed domain changed: %+v", snapshot.Devices)
	}
}

// 幂等：重复或倒退的 revision 不改任何内容。
func TestApplyPatchIsIdempotent(t *testing.T) {
	snapshot := Snapshot{Revision: 9, Sessions: []Session{{ID: "s1"}}}
	patch := patchFixture()
	if _, err := ApplyPatch(&snapshot, patch); !errors.Is(err, ErrStalePatch) {
		t.Fatalf("replaying the same revision = %v, want ErrStalePatch", err)
	}
	if snapshot.Sessions[0].ID != "s1" {
		t.Fatal("a stale patch changed state")
	}
	patch.Revision = 7
	if _, err := ApplyPatch(&snapshot, patch); !errors.Is(err, ErrStalePatch) {
		t.Fatalf("an older revision = %v, want ErrStalePatch", err)
	}
}

// 未知域必须报错而不是静默跳过：客户端不能猜宿主的语义。
func TestApplyPatchRejectsUnknownDomain(t *testing.T) {
	snapshot := Snapshot{Revision: 1}
	patch := PatchSet{Revision: 2, Domains: []DomainPatch{{Domain: "not-a-section", Value: json.RawMessage(`[]`)}}}
	if _, err := ApplyPatch(&snapshot, patch); !errors.Is(err, ErrUnknownDomain) {
		t.Fatalf("unknown domain = %v, want ErrUnknownDomain", err)
	}
	if snapshot.Revision != 1 {
		t.Fatal("a rejected patch advanced the revision")
	}
}

// 域清单与 Applier 必须一一对应：新增域忘了接线就会被这个测试挡住。
func TestEveryPatchDomainIsAppliable(t *testing.T) {
	snapshot := Snapshot{Revision: 1}
	revision := uint64(1)
	for _, domain := range AllPatchDomains {
		revision++
		patch := PatchSet{Revision: revision, Domains: []DomainPatch{{Domain: domain, Value: json.RawMessage(`null`)}}}
		if _, err := ApplyPatch(&snapshot, patch); err != nil {
			t.Fatalf("domain %s is not appliable: %v", domain, err)
		}
	}
}

// 字节账：一个只带会话列表的补丁远小于整份快照，这是 RM3 的收益来源。
func TestPatchBytesAreSmallForOneDomain(t *testing.T) {
	bytes, err := patchFixture().Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if bytes > 2048 {
		t.Fatalf("single-domain patch = %d bytes, over the 2 KiB frame budget", bytes)
	}
}

func TestApplyPatchRequiresASnapshot(t *testing.T) {
	if _, err := ApplyPatch(nil, patchFixture()); err == nil {
		t.Fatal("applying to a nil snapshot must fail")
	}
}

// opsFixture 造一个会话列表 + 消息 map 的补丁帧，便于逐条断言条目语义。
func opsFixture(revision uint64, ops ...PatchOp) PatchSet {
	return PatchSet{Revision: revision, Sequence: revision, Base: revision - 1, Ops: ops}
}

func sessionValue(t *testing.T, session Session) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// upsert 语义：同 id 覆盖且位置不变，新 id 追加到尾部。
func TestApplyPatchOpsUpsertOverwritesAndAppends(t *testing.T) {
	snapshot := Snapshot{Revision: 1, Sessions: []Session{
		{ID: "s1", Title: "First"}, {ID: "s2", Title: "Second"}, {ID: "s3", Title: "Third"},
	}, Devices: []Device{{ID: "d1"}}}
	patch := opsFixture(2,
		PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s2", Value: sessionValue(t, Session{ID: "s2", Title: "Rewritten"})},
		PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s4", Value: sessionValue(t, Session{ID: "s4", Title: "Appended"})},
	)
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 || report.Removes != 0 || report.NoopRemovals != 0 {
		t.Fatalf("report = %+v", report)
	}
	want := []string{"s1", "s2", "s3", "s4"}
	if len(snapshot.Sessions) != len(want) {
		t.Fatalf("sessions = %+v", snapshot.Sessions)
	}
	for i, id := range want {
		if snapshot.Sessions[i].ID != id {
			t.Fatalf("sessions[%d] = %q, want %q: %+v", i, snapshot.Sessions[i].ID, id, snapshot.Sessions)
		}
	}
	if snapshot.Sessions[1].Title != "Rewritten" {
		t.Fatalf("in-place upsert did not overwrite: %+v", snapshot.Sessions[1])
	}
	if len(snapshot.Devices) != 1 || snapshot.Devices[0].ID != "d1" {
		t.Fatalf("an unnamed domain changed: %+v", snapshot.Devices)
	}
}

// remove 语义：存在的 id 删除，不存在的 id 计为 noopRemovals 而不是错误。
func TestApplyPatchOpsRemoveIsIdempotent(t *testing.T) {
	snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "s1"}, {ID: "s2"}, {ID: "s3"}}}
	patch := opsFixture(2,
		PatchOp{Domain: DomainSessions, Op: PatchOpRemove, ID: "s2"},
		PatchOp{Domain: DomainSessions, Op: PatchOpRemove, ID: "gone"},
	)
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Removes != 1 || report.NoopRemovals != 1 {
		t.Fatalf("report = %+v, want one remove and one no-op", report)
	}
	if len(snapshot.Sessions) != 2 || snapshot.Sessions[0].ID != "s1" || snapshot.Sessions[1].ID != "s3" {
		t.Fatalf("remove did not keep the surviving order: %+v", snapshot.Sessions)
	}
}

// sessionIDs 按列表顺序取出会话 id，供位置语义逐条断言。
func sessionIDs(snapshot Snapshot) []string {
	ids := make([]string, 0, len(snapshot.Sessions))
	for _, session := range snapshot.Sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

// 位置语义：新 id 按 position 插入。空串与 "tail" 是历史上唯一的追加行为，
// "head" 让宿主“新会话插首位”的顺序能被增量表达，"index:<n>" 指定下标，
// 越界按 tail（列表比客户端记得的短）。
func TestApplyPatchOpsPlaceNewEntriesByPosition(t *testing.T) {
	for _, tc := range []struct {
		name     string
		position string
		want     []string
	}{
		{name: "default appends", position: "", want: []string{"s1", "s2", "s3", "s4"}},
		{name: "tail appends", position: PatchPositionTail, want: []string{"s1", "s2", "s3", "s4"}},
		{name: "head inserts first", position: PatchPositionHead, want: []string{"s4", "s1", "s2", "s3"}},
		{name: "index zero inserts first", position: PatchPositionIndexPrefix + "0", want: []string{"s4", "s1", "s2", "s3"}},
		{name: "index in the middle", position: PatchPositionIndexPrefix + "2", want: []string{"s1", "s2", "s4", "s3"}},
		{name: "index at the end", position: PatchPositionIndexPrefix + "3", want: []string{"s1", "s2", "s3", "s4"}},
		{name: "index past the end appends", position: PatchPositionIndexPrefix + "99", want: []string{"s1", "s2", "s3", "s4"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "s1"}, {ID: "s2"}, {ID: "s3"}}}
			applied, report, err := ApplyPatchReport(&snapshot, opsFixture(2,
				PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s4", Position: tc.position,
					Value: sessionValue(t, Session{ID: "s4", Title: "Inserted"})}))
			if err != nil || !applied {
				t.Fatalf("apply = %v, %v", applied, err)
			}
			if report.Upserts != 1 {
				t.Fatalf("report = %+v", report)
			}
			if got := sessionIDs(snapshot); !slices.Equal(got, tc.want) {
				t.Fatalf("order = %v, want %v", got, tc.want)
			}
			index := slices.Index(sessionIDs(snapshot), "s4")
			if snapshot.Sessions[index].Title != "Inserted" {
				t.Fatalf("the inserted row lost its value: %+v", snapshot.Sessions[index])
			}
		})
	}
}

// 位置只对“新条目”生效：已经在列表里的 id 覆盖后必须留在原位，否则一条改标题的
// 帧就会把行挪到别处。
func TestApplyPatchOpsKeepThePositionOfExistingEntries(t *testing.T) {
	snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "s1"}, {ID: "s2"}, {ID: "s3"}}}
	applied, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s3", Position: PatchPositionHead,
			Value: sessionValue(t, Session{ID: "s3", Title: "Rewritten"})}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if got, want := sessionIDs(snapshot), []string{"s1", "s2", "s3"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if snapshot.Sessions[2].Title != "Rewritten" {
		t.Fatalf("the existing row was not overwritten in place: %+v", snapshot.Sessions[2])
	}
}

// remove 忽略 position：删除不产生位置，存活条目的相对顺序不变。
func TestApplyPatchOpsRemoveIgnoresThePosition(t *testing.T) {
	for _, position := range []string{"", PatchPositionHead, PatchPositionIndexPrefix + "2"} {
		snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "s1"}, {ID: "s2"}, {ID: "s3"}}}
		applied, report, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: DomainSessions, Op: PatchOpRemove, ID: "s2", Position: position}))
		if err != nil || !applied {
			t.Fatalf("apply %q = %v, %v", position, applied, err)
		}
		if report.Removes != 1 {
			t.Fatalf("report = %+v", report)
		}
		if got, want := sessionIDs(snapshot), []string{"s1", "s3"}; !slices.Equal(got, want) {
			t.Fatalf("position %q moved the survivors: %v", position, got)
		}
	}
}

// 位置是一段词汇表而不是提示：认不出的写法必须报 ErrPatchOpPosition，且整帧
// 一条都没写（校验先于任何写入）。
func TestApplyPatchOpsRejectUnknownPositions(t *testing.T) {
	for _, position := range []string{"start", "HEAD", "index:", "index:x", "index:-1", "index:1.5", "index: 2", "head:0"} {
		snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "s1"}}}
		_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s2", Position: position,
				Value: sessionValue(t, Session{ID: "s2"})}))
		if !errors.Is(err, ErrPatchOpPosition) {
			t.Fatalf("position %q = %v, want ErrPatchOpPosition", position, err)
		}
		if snapshot.Revision != 1 || len(snapshot.Sessions) != 1 {
			t.Fatalf("a rejected frame changed state for position %q: %+v", position, snapshot)
		}
	}
}

// 同一帧先整域替换、再按位置插条目：head 以**整域结果**为基础，而不是以客户端
// 原来那份列表为基础。
func TestApplyPatchOpsPlaceHeadOnTopOfTheWholeSectionsOfTheSameFrame(t *testing.T) {
	sessions, err := json.Marshal([]Session{{ID: "s1", Title: "Whole"}, {ID: "s2", Title: "Whole"}})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "stale-1"}, {ID: "stale-2"}, {ID: "stale-3"}}}
	patch := opsFixture(2, PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s9",
		Position: PatchPositionHead, Value: sessionValue(t, Session{ID: "s9", Title: "Head of the whole section"})})
	patch.Domains = []DomainPatch{{Domain: DomainSessions, Value: sessions}}
	applied, _, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if got, want := sessionIDs(snapshot), []string{"s9", "s1", "s2"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

// 同一帧先整域替换、再按顺序应用 ops：ops 看到的是替换后的值。
func TestApplyPatchOpsFollowTheWholeSectionsOfTheSameFrame(t *testing.T) {
	sessions, err := json.Marshal([]Session{{ID: "s1", Title: "Whole"}})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "old"}}}
	patch := opsFixture(2,
		PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s1", Value: sessionValue(t, Session{ID: "s1", Title: "Op"})},
		PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s2", Value: sessionValue(t, Session{ID: "s2", Title: "Tail"})},
	)
	patch.Domains = []DomainPatch{{Domain: DomainSessions, Value: sessions}}
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 {
		t.Fatalf("report = %+v", report)
	}
	if len(snapshot.Sessions) != 2 || snapshot.Sessions[0].ID != "s1" || snapshot.Sessions[0].Title != "Op" ||
		snapshot.Sessions[1].ID != "s2" || snapshot.Sessions[1].Title != "Tail" {
		t.Fatalf("ops were not applied on top of the whole section: %+v", snapshot.Sessions)
	}
}

// 条目级 ops 只接受列表域：整域字段（settings/metrics）不可条目化。
func TestApplyPatchOpsRejectNonEntryDomains(t *testing.T) {
	for _, domain := range []PatchDomain{DomainSettings, DomainSessionGroups, DomainContextUsage, DomainProviders} {
		snapshot := Snapshot{Revision: 1}
		_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: domain, Op: PatchOpUpsert, ID: "x", Value: json.RawMessage(`{"id":"x"}`)}))
		if !errors.Is(err, ErrPatchOpDomain) {
			t.Fatalf("ops on %s = %v, want ErrPatchOpDomain", domain, err)
		}
		if snapshot.Revision != 1 {
			t.Fatalf("a rejected op on %s advanced the revision", domain)
		}
	}
	// messages 只能走消息专用的两种 op。
	_, _, err := ApplyPatchReport(&Snapshot{Revision: 1}, opsFixture(2,
		PatchOp{Domain: DomainMessages, Op: PatchOpUpsert, ID: "m1", Value: json.RawMessage(`{"id":"m1"}`)}))
	if !errors.Is(err, ErrPatchOpDomain) {
		t.Fatalf("a list op on messages = %v, want ErrPatchOpDomain", err)
	}
}

func TestApplyPatchOpsRejectUnknownOpAndDomain(t *testing.T) {
	_, _, err := ApplyPatchReport(&Snapshot{Revision: 1}, opsFixture(2,
		PatchOp{Domain: DomainSessions, Op: "replace", ID: "s1", Value: json.RawMessage(`{"id":"s1"}`)}))
	if !errors.Is(err, ErrUnknownPatchOp) {
		t.Fatalf("unknown op = %v, want ErrUnknownPatchOp", err)
	}
	_, _, err = ApplyPatchReport(&Snapshot{Revision: 1}, opsFixture(2,
		PatchOp{Domain: "not-a-section", Op: PatchOpUpsert, ID: "s1", Value: json.RawMessage(`{"id":"s1"}`)}))
	if !errors.Is(err, ErrUnknownDomain) {
		t.Fatalf("unknown op domain = %v, want ErrUnknownDomain", err)
	}
}

// upsert 的值必须自报与 op 相同的 id：否则客户端会存下一条“身份不符”的条目。
func TestApplyPatchOpsRequireValueToCarryTheOpID(t *testing.T) {
	snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "s1"}}}
	_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s1", Value: sessionValue(t, Session{ID: "s2"})}))
	if err == nil {
		t.Fatal("an upsert whose value carries another id must fail")
	}
	if snapshot.Revision != 1 || len(snapshot.Sessions) != 1 || snapshot.Sessions[0].ID != "s1" {
		t.Fatalf("a rejected frame changed state: %+v", snapshot)
	}
}

// 消息 map：upsertMessage 按 id 覆盖或追加，removeMessage 删除且缺失不报错。
func TestApplyPatchMessageOps(t *testing.T) {
	snapshot := Snapshot{Revision: 1, Messages: map[string][]Message{
		"s1": {{ID: "m1", SessionID: "s1", Role: "user"}, {ID: "m2", SessionID: "s1", Role: "assistant"}},
	}}
	message := func(id, text string) json.RawMessage {
		encoded, err := json.Marshal(Message{ID: id, SessionID: "s1", Role: "assistant", Blocks: []Block{{ID: id + "-b", Kind: "text", Text: text}}})
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	patch := opsFixture(2,
		PatchOp{Domain: DomainMessages, Op: PatchOpUpsertMessage, SessionID: "s1", ID: "m2", Value: message("m2", "rewritten")},
		PatchOp{Domain: DomainMessages, Op: PatchOpUpsertMessage, SessionID: "s1", ID: "m3", Value: message("m3", "appended")},
		PatchOp{Domain: DomainMessages, Op: PatchOpRemoveMessage, SessionID: "s1", ID: "m1"},
		PatchOp{Domain: DomainMessages, Op: PatchOpRemoveMessage, SessionID: "s1", ID: "gone"},
		PatchOp{Domain: DomainMessages, Op: PatchOpRemoveMessage, SessionID: "s2", ID: "m9"},
	)
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 || report.Removes != 1 || report.NoopRemovals != 2 {
		t.Fatalf("report = %+v", report)
	}
	if len(snapshot.Messages["s1"]) != 2 || snapshot.Messages["s1"][0].ID != "m2" || snapshot.Messages["s1"][1].ID != "m3" {
		t.Fatalf("messages = %+v", snapshot.Messages["s1"])
	}
	if text := snapshot.Messages["s1"][0].Blocks[0].Text; text != "rewritten" {
		t.Fatalf("upsertMessage did not overwrite in place: %q", text)
	}
	if _, ok := snapshot.Messages["s2"]; ok {
		t.Fatalf("removing from an absent conversation created it: %+v", snapshot.Messages)
	}

	// 位置语义对正文同样成立：新消息按 position 插进该会话的正文链表。
	applied, _, err = ApplyPatchReport(&snapshot, opsFixture(3,
		PatchOp{Domain: DomainMessages, Op: PatchOpUpsertMessage, SessionID: "s1", ID: "m0",
			Position: PatchPositionHead, Value: message("m0", "prepended")}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if got := []string{snapshot.Messages["s1"][0].ID, snapshot.Messages["s1"][1].ID, snapshot.Messages["s1"][2].ID}; !slices.Equal(got, []string{"m0", "m2", "m3"}) {
		t.Fatalf("messages = %v, want [m0 m2 m3]", got)
	}
}

func TestMessageBatchKeepsPriorSnapshotIntact(t *testing.T) {
	backing := []Message{{ID: "a"}, {ID: "b"}, {ID: "spare"}}
	held := Snapshot{Messages: map[string][]Message{"left": backing[:2], "right": {{ID: "x"}}}}
	upsert := func(session, id string) PatchOp {
		data, err := json.Marshal(Message{SessionID: session, ID: id, Role: "new"})
		if err != nil {
			t.Fatal(err)
		}
		return PatchOp{Domain: DomainMessages, Op: PatchOpUpsertMessage, SessionID: session, ID: id, Value: data}
	}
	patch := opsFixture(1,
		upsert("left", "c"),
		upsert("right", "x"),
		PatchOp{Domain: DomainMessages, Op: PatchOpRemoveMessage, SessionID: "left", ID: "a"},
		upsert("left", "b"),
	)
	bad := upsert("left", "wrong")
	bad.ID = "c"
	rejected := held
	if _, err := ApplyPatch(&rejected, opsFixture(1, append(patch.Ops, bad)...)); err == nil || rejected.Revision != 0 {
		t.Fatal("invalid final op was committed")
	}
	next := held
	if _, err := ApplyPatch(&next, patch); err != nil {
		t.Fatal(err)
	}
	left := next.Messages["left"]
	if len(left) != 2 || left[0].ID != "b" || left[1].ID != "c" || left[0].Role != "new" || next.Messages["right"][0].Role != "new" {
		t.Fatalf("wrong batch result: %+v", next.Messages)
	}
	if backing[0].ID != "a" || backing[1].Role != "" || backing[2].ID != "spare" || held.Messages["right"][0].Role != "" {
		t.Fatalf("prior snapshot was modified: %+v %+v", backing, held.Messages)
	}
}

// 条目级 ops 与整域补丁遵守同一条幂等规则。
func TestApplyPatchOpsAreIdempotent(t *testing.T) {
	snapshot := Snapshot{Revision: 3, Sessions: []Session{{ID: "s1"}}}
	patch := opsFixture(3, PatchOp{Domain: DomainSessions, Op: PatchOpRemove, ID: "s1"})
	if _, _, err := ApplyPatchReport(&snapshot, patch); !errors.Is(err, ErrStalePatch) {
		t.Fatalf("stale op frame = %v, want ErrStalePatch", err)
	}
	if len(snapshot.Sessions) != 1 {
		t.Fatal("a stale frame changed state")
	}
}

func TestApplyPatchPrunesBodiesForDeletedSessions(t *testing.T) {
	snapshot := Snapshot{
		Revision: 1,
		Sessions: []Session{{ID: "kept"}, {ID: "deleted"}},
		Messages: map[string][]Message{
			"kept":    {{ID: "kept-message", SessionID: "kept"}},
			"deleted": {{ID: "deleted-message", SessionID: "deleted"}},
		},
	}
	sessions, err := json.Marshal([]Session{{ID: "kept"}})
	if err != nil {
		t.Fatal(err)
	}
	// A scoped messages projection omits bodies it no longer carries. The
	// sessions domain is the authoritative deletion signal; omission alone
	// cannot mean deletion because ordinary scope changes also omit bodies.
	patch := PatchSet{Revision: 2, Domains: []DomainPatch{
		{Domain: DomainSessions, Value: sessions},
		{Domain: DomainMessages, Value: json.RawMessage(`{}`)},
	}}
	if _, err := ApplyPatch(&snapshot, patch); err != nil {
		t.Fatal(err)
	}
	if _, ok := snapshot.Messages["deleted"]; ok {
		t.Fatalf("deleted session body survived the sessions+messages patch: %+v", snapshot.Messages)
	}
	if len(snapshot.Messages["kept"]) != 1 || snapshot.Messages["kept"][0].ID != "kept-message" {
		t.Fatalf("kept session body changed: %+v", snapshot.Messages)
	}
}

func TestApplyPatchPrunesBodiesForRemovedSessionOp(t *testing.T) {
	messages := map[string][]Message{
		"kept":    {{ID: "kept-message", SessionID: "kept"}},
		"deleted": {{ID: "deleted-message", SessionID: "deleted"}},
	}
	snapshot := Snapshot{
		Revision: 1,
		Sessions: []Session{{ID: "kept"}, {ID: "deleted"}},
		Messages: messages,
	}
	patch := PatchSet{Revision: 2, Ops: []PatchOp{{Domain: DomainSessions, Op: PatchOpRemove, ID: "deleted"}}}
	if _, err := ApplyPatch(&snapshot, patch); err != nil {
		t.Fatal(err)
	}
	if _, ok := snapshot.Messages["deleted"]; ok {
		t.Fatalf("removed session body survived a session remove op: %+v", snapshot.Messages)
	}
	if len(snapshot.Messages["kept"]) != 1 || snapshot.Messages["kept"][0].ID != "kept-message" {
		t.Fatalf("kept session body changed: %+v", snapshot.Messages)
	}
	if _, ok := messages["deleted"]; !ok {
		t.Fatal("session remove pruning mutated the caller's message map")
	}
}

// VerifyEntryOps 是站点自证增量的重放器：只有“事件前 + ops == 事件后”才允许发 ops。
// 这里覆盖三种判定：精确重放相等、漏一条就不同、以及跨域/未知域被拒。
func TestVerifyEntryOpsReplaysTheWholeDelta(t *testing.T) {
	before := Snapshot{Files: []File{
		{ID: "a", ProjectID: "p", Path: "a.go", Name: "a.go", Version: 1},
		{ID: "b", ProjectID: "p", Path: "b.go", Name: "b.go", Version: 1},
	}}
	beforeEncoded, known := DomainValue(before, DomainFiles)
	if !known {
		t.Fatal("the files domain is not readable")
	}
	after := Snapshot{Files: []File{
		{ID: "a", ProjectID: "p", Path: "a.go", Name: "a.go", Version: 2},
		{ID: "c", ProjectID: "p", Path: "c.go", Name: "c.go", Version: 1},
	}}
	afterEncoded, _ := DomainValue(after, DomainFiles)
	changed, err := json.Marshal(File{ID: "a", ProjectID: "p", Path: "a.go", Name: "a.go", Version: 2})
	if err != nil {
		t.Fatal(err)
	}
	added, err := json.Marshal(File{ID: "c", ProjectID: "p", Path: "c.go", Name: "c.go", Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	ops := []PatchOp{
		{Domain: DomainFiles, Op: PatchOpRemove, ID: "b"},
		{Domain: DomainFiles, Op: PatchOpUpsert, ID: "a", Value: changed},
		{Domain: DomainFiles, Op: PatchOpUpsert, ID: "c", Position: PatchPositionIndexPrefix + "1", Value: added},
	}
	replayed, err := VerifyEntryOps(DomainFiles, beforeEncoded, ops)
	if err != nil {
		t.Fatal(err)
	}
	if string(replayed) != string(afterEncoded) {
		t.Fatalf("replay = %s, want %s", replayed, afterEncoded)
	}

	// 少一条 remove：重放留着 b，宿主已经没有它——这正是“证不出来”的样子。
	if _, err := VerifyEntryOps(DomainFiles, beforeEncoded, ops[1:]); err != nil {
		t.Fatal(err)
	} else if replayed, _ := VerifyEntryOps(DomainFiles, beforeEncoded, ops[1:]); string(replayed) == string(afterEncoded) {
		t.Fatal("an ops list that drops the removal still replayed to the post-event section")
	}

	// 跨域与未知域、缺失的 before 都必须是错误：验证器不能替调用方猜。
	if _, err := VerifyEntryOps(DomainFiles, beforeEncoded, []PatchOp{{Domain: DomainSessions, Op: PatchOpRemove, ID: "s"}}); !errors.Is(err, ErrPatchOpDomain) {
		t.Fatalf("cross-domain verification = %v, want ErrPatchOpDomain", err)
	}
	if _, err := VerifyEntryOps(PatchDomain("metrics2"), beforeEncoded, nil); !errors.Is(err, ErrUnknownDomain) {
		t.Fatalf("unknown domain = %v, want ErrUnknownDomain", err)
	}
	if _, err := VerifyEntryOps(DomainFiles, nil, nil); err == nil {
		t.Fatal("verification without a before value succeeded")
	}
}

// 与移动端同一套拼写规则：remove 忽略 position、upsertMessage 认位置、index 只认纯数字。
func TestPatchOpPositionParityWithTheClient(t *testing.T) {
	base := func() Snapshot {
		return Snapshot{Revision: 1, Sessions: []Session{{ID: "s_1"}, {ID: "s_2"}}}
	}
	// remove 带非法 position 不拒帧：删除不产生位置。
	snapshot := base()
	upsert, err := json.Marshal(Session{ID: "s_9"})
	if err != nil {
		t.Fatal(err)
	}
	patch := PatchSet{Revision: 2, Ops: []PatchOp{
		{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s_9", Position: "head", Value: upsert},
		{Domain: DomainSessions, Op: PatchOpRemove, ID: "s_2", Position: "middle"},
	}}
	if _, err := ApplyPatch(&snapshot, patch); err != nil {
		t.Fatalf("remove must ignore position: %v", err)
	}
	if len(snapshot.Sessions) != 2 || snapshot.Sessions[0].ID != "s_9" || snapshot.Sessions[1].ID != "s_1" {
		t.Fatalf("head upsert + remove = %+v", snapshot.Sessions)
	}

	// upsertMessage 的 head 必须生效。
	messages := Snapshot{Revision: 1, Messages: map[string][]Message{"s_1": {{ID: "m_2"}}}}
	value, err := json.Marshal(Message{ID: "m_1"})
	if err != nil {
		t.Fatal(err)
	}
	messagePatch := PatchSet{Revision: 2, Ops: []PatchOp{
		{Domain: DomainMessages, Op: PatchOpUpsertMessage, SessionID: "s_1", ID: "m_1", Position: "head", Value: value},
	}}
	if _, err := ApplyPatch(&messages, messagePatch); err != nil {
		t.Fatal(err)
	}
	if got := messages.Messages["s_1"]; len(got) != 2 || got[0].ID != "m_1" {
		t.Fatalf("upsertMessage head = %+v", got)
	}

	// index:+1 / index:-0 / index: 都拒帧，与 Dart 端一致。
	for _, position := range []string{"index:+1", "index:-0", "index:", "HEAD"} {
		snapshot := base()
		bad := PatchSet{Revision: 2, Ops: []PatchOp{
			{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s_9", Position: position, Value: upsert},
		}}
		if _, err := ApplyPatch(&snapshot, bad); !errors.Is(err, ErrPatchOpPosition) {
			t.Fatalf("position %q = %v, want ErrPatchOpPosition", position, err)
		}
	}
}
