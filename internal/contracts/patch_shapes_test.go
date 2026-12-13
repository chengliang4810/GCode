package contracts

// 本文件钉住三种“整段就地写”的 op 形状；Go 侧 `ApplyPatch` 是唯一实现
//（原 Dart 客户端已移除，2026-12-01），线上拼写如下：
//
//	{"domain":"settings","op":"patchSettings","value":{"<点路径>":<新值>,…}}
//	{"domain":"metrics","op":"upsert","id":"<sessionId>","value":{…}}
//	{"domain":"metrics","op":"remove","id":"<sessionId>"}
//	{"domain":"sessions","op":"reorder","ids":[…]}
//
// 每组都做两件事（缺一不可）：
//   - 等价性：把 ops 应用到**事件前**的区段，结果必须与**事件后**的区段逐字节相等
//     （走的是 VerifyEntryOps → ApplyPatch 本身，不是另写一套解释）；
//   - 拒绝：错误码是类型化的（ErrPatchSettingsField / ErrPatchReorderIDs /
//     ErrPatchOpDomain），而且被拒的帧一个字节都不改。
//
// 字段路径表是客户端的唯一来源；多一条或少一条都会让宿主发出
// 客户端读不了的字段，所以那张表由 TestPatchSettingsFieldPathsMatchTheClient 钉死。

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

// settingsBeforeAfter 造一对“只改了 appearance 三个字段”的设置对象。
func settingsBeforeAfter() (Settings, Settings) {
	before := Settings{
		SidebarWidth: 320,
		Appearance: AppearanceSettings{
			MotionPreference:  "system",
			PauseInBackground: true,
			Mode:              "system",
			ThemeID:           "day",
			Font:              "Inter",
			FontSize:          15,
			CodeFontSize:      13,
			ReduceMotion:      false,
		},
		General: GeneralSettings{Language: "zh-CN", SendBehavior: "enter"},
	}
	after := before
	after.Appearance.Mode = "night"
	after.Appearance.FontSize = 17
	after.Appearance.ReduceMotion = true
	return before, after
}

// TestPatchSettingsFieldPathsMatchTheClient 是路径词表的对账点：这些就是客户端
// 字段词表（顺序也一致），Go 侧多发一条会让移动端判
// `settings-field`，少发一条则字段永远同步不过去。
func TestPatchSettingsFieldPathsMatchTheClient(t *testing.T) {
	want := []string{
		"revision",
		"appearance.mode",
		"appearance.themeId",
		"appearance.fontSize",
		"appearance.codeFontSize",
		"appearance.reduceMotion",
		"appearance.pauseInBackground",
	}
	if got := SettingsFieldPaths(); !slices.Equal(got, want) {
		t.Fatalf("patchSettings paths = %v, want the client's %v", got, want)
	}
	// 值表的键集合必须与路径表一致，否则引擎算出的“变了哪些字段”会漏项。
	values := SettingsFieldValues(settingsBeforeAfterFixture())
	if len(values) != len(want) {
		t.Fatalf("SettingsFieldValues returned %d paths, want %d: %v", len(values), len(want), values)
	}
	for _, path := range want {
		if _, ok := values[path]; !ok {
			t.Fatalf("SettingsFieldValues misses %q", path)
		}
	}
}

func settingsBeforeAfterFixture() Settings {
	before, _ := settingsBeforeAfter()
	return before
}

// settingsSection 编码一个设置对象，作为“区段”的字节基准。
func settingsSection(t *testing.T, settings Settings) []byte {
	t.Helper()
	encoded, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// patchSettingsOp 造一条 patchSettings op。
func patchSettingsOp(t *testing.T, fields map[string]any) PatchOp {
	t.Helper()
	value, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return PatchOp{Domain: DomainSettings, Op: PatchOpPatchSettings, Value: value}
}

// TestPatchSettingsReplaysThePostEventSection 是 patchSettings 的等价性证明：
// 事件前的设置 + 一条只带变化字段的 op == 事件后的设置（逐字节）。
func TestPatchSettingsReplaysThePostEventSection(t *testing.T) {
	before, after := settingsBeforeAfter()
	ops := []PatchOp{patchSettingsOp(t, map[string]any{
		"appearance.mode":         after.Appearance.Mode,
		"appearance.fontSize":     after.Appearance.FontSize,
		"appearance.reduceMotion": after.Appearance.ReduceMotion,
	})}
	replayed, err := VerifyEntryOps(DomainSettings, settingsSection(t, before), ops)
	if err != nil {
		t.Fatal(err)
	}
	if want := settingsSection(t, after); string(replayed) != string(want) {
		t.Fatalf("replay = %s, want %s", replayed, want)
	}

	// 帧级的同一件事：ApplyPatch 之后整份设置逐字段相等。
	snapshot := Snapshot{Revision: 1, Settings: before}
	applied, report, err := ApplyPatchReport(&snapshot, opsFixture(2, ops...))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 1 || report.Removes != 0 || report.NoopRemovals != 0 {
		t.Fatalf("report = %+v, want one upsert", report)
	}
	if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, after)) {
		t.Fatalf("settings = %s, want %s", got, settingsSection(t, after))
	}
}

// TestPatchSettingsWritesOnlyTheNamedFields 断言“没点名的字段一个都不动”：
// 这正是宿主能把 4 KB 的整域帧缩成几十字节的理由。
func TestPatchSettingsWritesOnlyTheNamedFields(t *testing.T) {
	before, _ := settingsBeforeAfter()
	snapshot := Snapshot{Revision: 1, Settings: before}
	applied, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		patchSettingsOp(t, map[string]any{"appearance.themeId": "night"})))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	want := before
	want.Appearance.ThemeID = "night"
	if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, want)) {
		t.Fatalf("settings = %s, want only themeId changed: %s", got, settingsSection(t, want))
	}
}

// TestPatchSettingsNumberOfPathsAgreeWithTheClient 断言数字路径两种 JSON 拼写都收：
// `17` 与 `17.0` 是同一个字号（客户端同样收 num）。
func TestPatchSettingsNumberOfPathsAgreeWithTheClient(t *testing.T) {
	for _, raw := range []string{`{"appearance.fontSize":17}`, `{"appearance.fontSize":17.0}`} {
		snapshot := Snapshot{Revision: 1, Settings: settingsBeforeAfterFixture()}
		patch := opsFixture(2, PatchOp{Domain: DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(raw)})
		if _, _, err := ApplyPatchReport(&snapshot, patch); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if got := snapshot.Settings.Appearance.FontSize; got != 17 {
			t.Fatalf("%s wrote fontSize %v, want 17", raw, got)
		}
	}
}

// TestPatchSettingsEmptyObjectChangesNothing：空对象是“没有字段”的更小帧，不是
// 畸形帧，也不是一条 upsert（与客户端返回 noop:false 且不重建模型一致）。
func TestPatchSettingsEmptyObjectChangesNothing(t *testing.T) {
	before, _ := settingsBeforeAfter()
	snapshot := Snapshot{Revision: 1, Settings: before}
	applied, report, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(`{}`)}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 0 {
		t.Fatalf("an empty field set counted %+v", report)
	}
	if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, before)) {
		t.Fatalf("an empty field set changed settings: %s", got)
	}
}

// TestPatchSettingsRejectsUnknownPathsAndKinds 是错误码：本端不投影的路径、类型
// 不符的值都必须是 ErrPatchSettingsField（线码 settings-field），并且整帧不写。
func TestPatchSettingsRejectsUnknownPathsAndKinds(t *testing.T) {
	for _, value := range []string{
		`{"revision":0}`,
		`{"revision":null}`,
		`{"revision":1.5}`,
		`{"revision":18446744073709551616}`,
		`{"appearance.notAField":"x"}`,
		`{"appearance":"system"}`,
		`{"":"system"}`,
		`{"appearance.fontSize":"big"}`,
		`{"appearance.mode":5}`,
		`{"appearance.reduceMotion":"yes"}`,
		`{"appearance.themeId":null}`,
	} {
		before, _ := settingsBeforeAfter()
		snapshot := Snapshot{Revision: 1, Settings: before}
		_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(value)}))
		if !errors.Is(err, ErrPatchSettingsField) {
			t.Fatalf("patchSettings %s = %v, want ErrPatchSettingsField", value, err)
		}
		if snapshot.Revision != 1 {
			t.Fatalf("a rejected patchSettings %s advanced the revision", value)
		}
		if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, before)) {
			t.Fatalf("a rejected patchSettings %s changed settings: %s", value, got)
		}
	}
	// 整个 value 不是对象：与客户端同一类形状错误（domain-shape），不是路径错误。
	for _, value := range []string{`[]`, `"appearance.mode"`, `5`, `null`} {
		_, _, err := ApplyPatchReport(&Snapshot{Revision: 1}, opsFixture(2,
			PatchOp{Domain: DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(value)}))
		if err == nil {
			t.Fatalf("patchSettings with a non-object value %s was accepted", value)
		}
	}
}

// TestPatchSettingsIsOnlyForSettings：字段级词表只挂在 settings 上，别的区段收到
// patchSettings 是域错误（与客户端域错误码一致）。
func TestPatchSettingsIsOnlyForSettings(t *testing.T) {
	for _, domain := range []PatchDomain{DomainMetrics, DomainSessions, DomainModels} {
		_, _, err := ApplyPatchReport(&Snapshot{Revision: 1}, opsFixture(2,
			PatchOp{Domain: domain, Op: PatchOpPatchSettings, Value: json.RawMessage(`{"appearance.mode":"night"}`)}))
		if !errors.Is(err, ErrPatchOpDomain) {
			t.Fatalf("patchSettings on %s = %v, want ErrPatchOpDomain", domain, err)
		}
	}
}

// metricsEntry 编码一条会话统计。
func metricsEntry(t *testing.T, turns int) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(ConversationMetrics{Total: ExecutionMetrics{Turns: turns}})
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func metricsSnapshot(t *testing.T, ids ...string) Snapshot {
	t.Helper()
	metrics := make(map[string]ConversationMetrics, len(ids))
	for i, id := range ids {
		var entry ConversationMetrics
		if err := json.Unmarshal(metricsEntry(t, i+1), &entry); err != nil {
			t.Fatal(err)
		}
		metrics[id] = entry
	}
	return Snapshot{Revision: 1, Metrics: metrics}
}

// TestPatchMetricsMapOps 覆盖 map 域的两种 op：upsert 写键、remove 删键，删一个
// 不存在的键计 noopRemovals 而不是错误（与列表域的 remove 同一套幂等语义）。
func TestPatchMetricsMapOps(t *testing.T) {
	snapshot := metricsSnapshot(t, "s_1", "s_2")
	patch := opsFixture(2,
		PatchOp{Domain: DomainMetrics, Op: PatchOpUpsert, ID: "s_1", Value: metricsEntry(t, 9)},
		PatchOp{Domain: DomainMetrics, Op: PatchOpUpsert, ID: "s_3", Value: metricsEntry(t, 4)},
		PatchOp{Domain: DomainMetrics, Op: PatchOpRemove, ID: "s_2"},
		PatchOp{Domain: DomainMetrics, Op: PatchOpRemove, ID: "gone"},
	)
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 || report.Removes != 1 || report.NoopRemovals != 1 {
		t.Fatalf("report = %+v, want 2 upserts / 1 remove / 1 no-op", report)
	}
	if got := snapshot.Metrics["s_1"].Total.Turns; got != 9 {
		t.Fatalf("s_1 turns = %d, want the rewritten 9", got)
	}
	if snapshot.Metrics["s_3"].Total.Turns != 4 {
		t.Fatalf("s_3 was not written: %+v", snapshot.Metrics)
	}
	if _, exists := snapshot.Metrics["s_2"]; exists {
		t.Fatalf("s_2 survived its removal: %+v", snapshot.Metrics)
	}
}

// TestPatchMetricsReplaysThePostEventSection 是 map 域的等价性证明：
// 事件前的 metrics + ops == 事件后的 metrics（逐字节）。
func TestPatchMetricsReplaysThePostEventSection(t *testing.T) {
	before := metricsSnapshot(t, "s_1", "s_2")
	after := metricsSnapshot(t, "s_1", "s_3")
	beforeEncoded, known := DomainValue(before, DomainMetrics)
	if !known {
		t.Fatal("the metrics domain is not readable")
	}
	ops := []PatchOp{
		{Domain: DomainMetrics, Op: PatchOpRemove, ID: "s_2"},
		{Domain: DomainMetrics, Op: PatchOpUpsert, ID: "s_3", Value: metricsEntry(t, 2)},
	}
	replayed, err := VerifyEntryOps(DomainMetrics, beforeEncoded, ops)
	if err != nil {
		t.Fatal(err)
	}
	afterEncoded, _ := DomainValue(after, DomainMetrics)
	if string(replayed) != string(afterEncoded) {
		t.Fatalf("replay = %s, want %s", replayed, afterEncoded)
	}
}

// TestPatchMetricsIgnoresThePosition 断言 map 域从不读 position：客户端只在列表
// upsert 上解析位置，所以带一个非法 position 的 map op 不拒帧。
func TestPatchMetricsIgnoresThePosition(t *testing.T) {
	snapshot := metricsSnapshot(t, "s_1")
	applied, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: DomainMetrics, Op: PatchOpUpsert, ID: "s_2", Position: "middle", Value: metricsEntry(t, 1)}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if _, exists := snapshot.Metrics["s_2"]; !exists {
		t.Fatalf("s_2 was not written: %+v", snapshot.Metrics)
	}
}

// TestPatchMetricsRequiresAnObjectEntry：map 域的 value 就是条目本身，一个标量或
// 缺失的值会把真条目替换成空白条目，所以整帧拒绝。
func TestPatchMetricsRequiresAnObjectEntry(t *testing.T) {
	for _, value := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`5`), json.RawMessage(`[]`)} {
		snapshot := metricsSnapshot(t, "s_1")
		_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: DomainMetrics, Op: PatchOpUpsert, ID: "s_1", Value: value}))
		if err == nil {
			t.Fatalf("metrics upsert with value %s was accepted", value)
		}
		if snapshot.Revision != 1 || len(snapshot.Metrics) != 1 {
			t.Fatalf("a rejected metrics op changed state: %+v", snapshot)
		}
	}
}

// TestPatchReorderAppliesTheWholeOrder 覆盖 sessions 的一次性整表顺序：条目只是
// 换位置，值不重写；三个计数器都不动（不插入、不删除）。
func TestPatchReorderAppliesTheWholeOrder(t *testing.T) {
	snapshot := Snapshot{Revision: 1, Sessions: []Session{
		{ID: "s_1", Title: "First"}, {ID: "s_2", Title: "Second"}, {ID: "s_3", Title: "Third"},
	}}
	applied, report, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: DomainSessions, Op: PatchOpReorder, IDs: []string{"s_3", "s_1", "s_2"}}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 0 || report.Removes != 0 || report.NoopRemovals != 0 {
		t.Fatalf("a reorder counted as an entry change: %+v", report)
	}
	if got, want := sessionIDs(snapshot), []string{"s_3", "s_1", "s_2"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if snapshot.Sessions[1].Title != "First" {
		t.Fatalf("a reorder rewrote a row instead of moving it: %+v", snapshot.Sessions)
	}

	// 同一帧里 reorder 之后再 upsert：ops 看到的是重排后的顺序。
	applied, _, err = ApplyPatchReport(&snapshot, opsFixture(3,
		PatchOp{Domain: DomainSessions, Op: PatchOpReorder, IDs: []string{"s_2", "s_3", "s_1"}},
		PatchOp{Domain: DomainSessions, Op: PatchOpUpsert, ID: "s_1", Value: sessionValue(t, Session{ID: "s_1", Title: "Renamed"})}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if got, want := sessionIDs(snapshot), []string{"s_2", "s_3", "s_1"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if snapshot.Sessions[2].Title != "Renamed" {
		t.Fatalf("the follow-up upsert missed the reordered list: %+v", snapshot.Sessions)
	}
}

// TestPatchReorderReplaysThePostEventSection 是 reorder 的等价性证明：
// 事件前的 sessions + 一条 reorder == 事件后（顺序不同、行内容不变）。
func TestPatchReorderReplaysThePostEventSection(t *testing.T) {
	before := Snapshot{Revision: 1, Sessions: []Session{
		{ID: "s_1", Title: "First"}, {ID: "s_2", Title: "Second"}, {ID: "s_3", Title: "Third"},
	}}
	after := Snapshot{Sessions: []Session{before.Sessions[2], before.Sessions[0], before.Sessions[1]}}
	beforeEncoded, _ := DomainValue(before, DomainSessions)
	afterEncoded, _ := DomainValue(after, DomainSessions)
	replayed, err := VerifyEntryOps(DomainSessions, beforeEncoded,
		[]PatchOp{{Domain: DomainSessions, Op: PatchOpReorder, IDs: []string{"s_3", "s_1", "s_2"}}})
	if err != nil {
		t.Fatal(err)
	}
	if string(replayed) != string(afterEncoded) {
		t.Fatalf("replay = %s, want %s", replayed, afterEncoded)
	}
}

// TestPatchReorderRejectsAnythingButAPermutation 是 reorder 的错误码：数量不符、
// 空 id、重复、不存在的 id 都是 ErrPatchReorderIDs（线码 reorder-ids）；猜一个能
// 用的顺序会让客户端长出一条、少掉一条或让同一行出现两次。
func TestPatchReorderRejectsAnythingButAPermutation(t *testing.T) {
	for _, ids := range [][]string{
		{"s_3", "s_1"},
		{"s_1", "s_1", "s_2"},
		{"s_9", "s_2", "s_3"},
		{"s_1", "", "s_2"},
	} {
		snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "s_1"}, {ID: "s_2"}, {ID: "s_3"}}}
		_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: DomainSessions, Op: PatchOpReorder, IDs: ids}))
		if !errors.Is(err, ErrPatchReorderIDs) {
			t.Fatalf("reorder ids %v = %v, want ErrPatchReorderIDs", ids, err)
		}
		if got, want := sessionIDs(snapshot), []string{"s_1", "s_2", "s_3"}; !slices.Equal(got, want) {
			t.Fatalf("a rejected reorder %v changed the order: %v", ids, got)
		}
		if snapshot.Revision != 1 {
			t.Fatalf("a rejected reorder %v advanced the revision", ids)
		}
	}
	// 只有 sessions 有“自己的顺序”：别的区段的排序由行字段决定。
	for _, domain := range []PatchDomain{DomainRuns, DomainFiles, DomainMetrics} {
		_, _, err := ApplyPatchReport(&Snapshot{Revision: 1}, opsFixture(2,
			PatchOp{Domain: domain, Op: PatchOpReorder, IDs: []string{"x"}}))
		if !errors.Is(err, ErrPatchOpDomain) {
			t.Fatalf("reorder on %s = %v, want ErrPatchOpDomain", domain, err)
		}
	}
}

// TestPatchSettingsRejectsAWholeFrameWithOneBadField 断言“一条坏 op 不留下半截状态”：
// 帧里第一条 op 合法、第二条路径不在词表里，整帧被拒，设置对象一个字节都没变。
func TestPatchSettingsRejectsAWholeFrameWithOneBadField(t *testing.T) {
	before, _ := settingsBeforeAfter()
	snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "s_1"}}, Settings: before}
	_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: DomainSessions, Op: PatchOpRemove, ID: "s_1"},
		PatchOp{Domain: DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(`{"appearance.nope":1}`)}))
	if !errors.Is(err, ErrPatchSettingsField) {
		t.Fatalf("a frame with one unknown field = %v, want ErrPatchSettingsField", err)
	}
	if len(snapshot.Sessions) != 1 {
		t.Fatalf("the accepted op of a rejected frame was written: %+v", snapshot.Sessions)
	}
	if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, before)) {
		t.Fatalf("a rejected frame changed settings: %s", got)
	}
}

// TestPatchRejectedFrameWritesNothing 把“拒绝即零写入”钉在整域上也成立：一帧里既
// 有整域替换、又有一条不可能成立的 reorder（ids 不是排列，要看当前区段才知道），
// 整帧被拒后连整域都不能落地——否则客户端会停在一个宿主从未有过的状态上。
func TestPatchRejectedFrameWritesNothing(t *testing.T) {
	sessions, err := json.Marshal([]Session{{ID: "s_0", Title: "Whole section"}})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Revision: 1, Sessions: []Session{{ID: "s_1"}, {ID: "s_2"}}}
	patch := opsFixture(2, PatchOp{Domain: DomainSessions, Op: PatchOpReorder, IDs: []string{"s_1"}})
	patch.Domains = []DomainPatch{{Domain: DomainSessions, Value: sessions}}
	_, _, err = ApplyPatchReport(&snapshot, patch)
	if !errors.Is(err, ErrPatchReorderIDs) {
		t.Fatalf("apply = %v, want ErrPatchReorderIDs", err)
	}
	if got, want := sessionIDs(snapshot), []string{"s_1", "s_2"}; !slices.Equal(got, want) {
		t.Fatalf("a rejected frame wrote the whole section: %v", got)
	}
	if snapshot.Revision != 1 {
		t.Fatalf("a rejected frame advanced the revision to %d", snapshot.Revision)
	}
}

// TestExtendedPatchOpWireShapes 逐字钉住三种新形状的线上拼写（键名、顺序、省略），
// 与 `PatchOp` 的文档块完全一致。
func TestExtendedPatchOpWireShapes(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   PatchOp
		want string
	}{
		{
			name: "reorder",
			op:   PatchOp{Domain: DomainSessions, Op: PatchOpReorder, IDs: []string{"s_2", "s_1"}},
			want: `{"domain":"sessions","op":"reorder","ids":["s_2","s_1"]}`,
		},
		{
			name: "metrics upsert",
			op:   PatchOp{Domain: DomainMetrics, Op: PatchOpUpsert, ID: "s_1", Value: json.RawMessage(`{"total":{"turns":2}}`)},
			want: `{"domain":"metrics","op":"upsert","id":"s_1","value":{"total":{"turns":2}}}`,
		},
		{
			name: "metrics remove",
			op:   PatchOp{Domain: DomainMetrics, Op: PatchOpRemove, ID: "s_1"},
			want: `{"domain":"metrics","op":"remove","id":"s_1"}`,
		},
		{
			name: "patchSettings",
			op:   PatchOp{Domain: DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(`{"appearance.themeId":"night"}`)},
			want: `{"domain":"settings","op":"patchSettings","value":{"appearance.themeId":"night"}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := json.Marshal(tc.op)
			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != tc.want {
				t.Fatalf("wire shape = %s, want %s", encoded, tc.want)
			}
		})
	}
}

// TestPatchFrameDecodesTheClientShapes 解析客户端文档里逐字给出的三个帧，证明两端
// 说的是同一套字节（不是“大致相同”）。
func TestPatchFrameDecodesTheClientShapes(t *testing.T) {
	frame := `{"revision":2,"sequence":1,"baseRevision":1,"domains":[],"ops":[
		{"domain":"settings","op":"patchSettings","value":{"appearance.mode":"night"}},
		{"domain":"metrics","op":"upsert","id":"s_1","value":{"total":{"turns":2}}},
		{"domain":"sessions","op":"reorder","ids":["s_2","s_1"]}
	]}`
	var patch PatchSet
	if err := json.Unmarshal([]byte(frame), &patch); err != nil {
		t.Fatal(err)
	}
	if len(patch.Ops) != 3 {
		t.Fatalf("decoded %d ops, want 3: %+v", len(patch.Ops), patch.Ops)
	}
	if !slices.Equal(patch.Ops[2].IDs, []string{"s_2", "s_1"}) {
		t.Fatalf("reorder ids = %v", patch.Ops[2].IDs)
	}
	snapshot := Snapshot{
		Revision: 1,
		Sessions: []Session{{ID: "s_1", Title: "First"}, {ID: "s_2", Title: "Second"}},
		Settings: settingsBeforeAfterFixture(),
		Metrics:  map[string]ConversationMetrics{"s_1": {}},
	}
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 {
		t.Fatalf("report = %+v, want the settings and the metrics upsert", report)
	}
	if got, want := sessionIDs(snapshot), []string{"s_2", "s_1"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if snapshot.Settings.Appearance.Mode != "night" {
		t.Fatalf("the settings field was not written: %+v", snapshot.Settings.Appearance)
	}
	if snapshot.Metrics["s_1"].Total.Turns != 2 {
		t.Fatalf("the metrics entry was not written: %+v", snapshot.Metrics["s_1"])
	}
}
