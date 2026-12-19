package engine

// 本文件是三种“整段就地写”的 op 形状在引擎侧的上线证据（形状本身与移动端的
// `_applyOp` 逐字一致，契约侧的对账见 internal/contracts/patch_shapes_test.go）：
//
//   - settings.changed 走 patchSettings：只带变了的字段，12 会话夹具下 ≤ 2 KiB（R1），
//     应用后与宿主逐区段相等；词表之外的字段变化退回整段（约 4 KB），这条回退是
//     **记录**，不是把断言放宽；
//   - session.reorder 的 reorder 分支：`reorder` op 只换列表顺序，而宿主这条路径改的是
//     每一行的 GroupID/GroupOrder（session_reorder.go），列表下标一个都不动。这里把
//     “证不出等价”本身断言下来（PlanB 的证伪），并记录它仍然整段的实测字节；
//   - metrics：**没有任何 kind 在域集合里点名它**，所以没有发布点可接；这里把
//     “确实没有发布点”写成门禁，免得后来被当成漏接。
//
// 三处都不是口味问题：ops 表达不了的东西就整段发（字节代价），猜错是客户端状态错。

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
)

// wholeDomainFrameBytes 是“同一帧换成整域发送”的字节账（改动前口径）：把该 kind
// 的域集合按整段编码进一个帧，用于改前/改后对照。
func wholeDomainFrameBytes(t *testing.T, snapshot contracts.Snapshot, kind string) int {
	t.Helper()
	patch := contracts.PatchSet{Revision: snapshot.Revision + 1, Sequence: 1, Base: snapshot.Revision}
	for _, domain := range patchDomains(kind) {
		value, known := contracts.DomainValue(snapshot, domain)
		if !known {
			t.Fatalf("%s names %s, which is not readable", kind, domain)
		}
		patch.Domains = append(patch.Domains, contracts.DomainPatch{Domain: domain, Value: value})
	}
	encoded, err := patch.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// TestPatchSettingsFrameCarriesOnlyTheChangedFields 覆盖 settings.changed 的真实站点：
// 只改一个词表内的字段时，帧里没有整段 Settings，只有一条 patchSettings op，字节进
// R1，而且订阅者只应用这一帧之后与宿主逐区段相等。
func TestPatchSettingsFrameCarriesOnlyTheChangedFields(t *testing.T) {
	core := patchSitesFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot

	updated := base.Settings
	updated.Appearance.FontSize = base.Settings.Appearance.FontSize + 2
	updated.Appearance.ReduceMotion = !base.Settings.Appearance.ReduceMotion
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &updated}); err != nil {
		t.Fatal(err)
	}
	frames := drainPatchFrames(t, events, &view, map[string]int{})
	if len(frames) != 1 || frames[0].Kind != "settings.changed" {
		t.Fatalf("settings.update published %d frame(s): %+v", len(frames), frames)
	}
	frame := frames[0].Patch
	if slices.ContainsFunc(frame.Domains, func(domain contracts.DomainPatch) bool {
		return domain.Domain == contracts.DomainSettings
	}) {
		t.Fatalf("settings.changed shipped the whole 4 KB settings object: %+v", frame.Domains)
	}
	if len(frame.Ops) != 1 || frame.Ops[0].Op != contracts.PatchOpPatchSettings {
		t.Fatalf("settings.changed must carry one patchSettings op: %+v", frame.Ops)
	}
	var fields map[string]any
	if err := json.Unmarshal(frame.Ops[0].Value, &fields); err != nil {
		t.Fatal(err)
	}
	// 只带变了的字段：多一个字段就是白发的字节，少一个字段客户端就停在旧值上。
	want := []string{"appearance.fontSize", "appearance.reduceMotion", "revision"}
	got := make([]string, 0, len(fields))
	for path := range fields {
		got = append(got, path)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("patchSettings carried %v, want exactly the changed fields %v", got, want)
	}

	encoded, err := frame.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	before := wholeDomainFrameBytes(t, base, "settings.changed")
	t.Logf("settings.changed: %d B field-level patch (was %d B whole section; R1 limit 2048 B)", encoded, before)
	if encoded > 2048 {
		t.Fatalf("settings.changed is %d B, over the 2 KiB gate", encoded)
	}

	after, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertPatchSections(t, "settings.update", view, after)
}

// TestPatchSettingsFallsBackOutsideTheFieldVocabulary 是回退的那一半：ShowIcons 不在
// `contracts.SettingsFieldPaths()` 里，字段级增量根本表达不了它，所以整段 Settings 是
// 唯一诚实的帧。这里记录真实字节，**不**放宽 settings.changed 的 2 KiB 断言——那条
// 断言管的是词表内的变化（上一个用例），这里管的是“回退仍然发生且仍然正确”。
func TestPatchSettingsFallsBackOutsideTheFieldVocabulary(t *testing.T) {
	core := patchSitesFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot

	updated := base.Settings
	updated.ShowIcons = !base.Settings.ShowIcons
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &updated}); err != nil {
		t.Fatal(err)
	}
	frames := drainPatchFrames(t, events, &view, map[string]int{})
	if len(frames) != 1 || frames[0].Kind != "settings.changed" {
		t.Fatalf("settings.update published %d frame(s): %+v", len(frames), frames)
	}
	frame := frames[0].Patch
	if !slices.ContainsFunc(frame.Domains, func(domain contracts.DomainPatch) bool {
		return domain.Domain == contracts.DomainSettings
	}) {
		t.Fatalf("a field outside the vocabulary must ship the whole settings section: %+v", frame)
	}
	if len(frame.Ops) != 0 {
		t.Fatalf("the fallback frame still carried ops: %+v", frame.Ops)
	}
	encoded, err := frame.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	whole := 0
	if initial.Snapshot != nil {
		projected, err := json.Marshal(*initial.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
		whole = len(projected)
	}
	t.Logf("settings.changed (field outside the patchSettings vocabulary): %d B whole section (whole projection %d B)", encoded, whole)
	if encoded >= whole {
		t.Fatalf("the fallback frame (%d B) is not smaller than the whole projection (%d B)", encoded, whole)
	}

	after, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertPatchSections(t, "settings.update (outside the vocabulary)", view, after)
}

// TestPatchReorderCannotExpressTheSessionReorderBranch 是 PlanB 的证伪：拿宿主的
// 真实行为去打 `reorder` op——把事件前 Sessions 的 id 按事件后的顺序写成一条 reorder，
// 重放结果与事件后的区段**不相等**，因为真正变的是每一行的 GroupID/GroupOrder。
//
// 结论因此是确定的：这条分支退回整域，不是漏接；把 reorder op 和整段 Sessions 混进
// 同一帧更糟——那是“顺序变了”和“顺序没变”两个相反的声明。实测字节记在这里。
func TestPatchReorderCannotExpressTheSessionReorderBranch(t *testing.T) {
	core := patchSitesFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	beforeSessions, known := contracts.DomainValue(view, contracts.DomainSessions)
	if !known {
		t.Fatal("the sessions domain is not readable")
	}

	if err := core.ReorderSession(ctx, contracts.ReorderSession{Reorder: &contracts.ReorderInput{
		SourceID: base.Sessions[4].ID, TargetID: base.Sessions[3].ID, After: true,
	}}); err != nil {
		t.Fatal(err)
	}
	var frame *contracts.PatchSet
	for frame == nil {
		select {
		case <-ctx.Done():
			t.Fatal("session.reorder published no typed delta")
		case raw, ok := <-events.stream:
			event := events.encode(t, raw)
			if !ok {
				t.Fatal("subscription closed before session.reorder")
			}
			if event.Snapshot != nil {
				view = *event.Snapshot
			}
			if event.Patch == nil {
				continue
			}
			if _, _, err := contracts.ApplyPatchReport(&view, *event.Patch); err != nil {
				t.Fatalf("apply %s: %v", event.Kind, err)
			}
			if event.Kind == "session.edited" {
				frame = event.Patch
			}
		}
	}
	if !slices.ContainsFunc(frame.Domains, func(domain contracts.DomainPatch) bool {
		return domain.Domain == contracts.DomainSessions
	}) {
		t.Fatalf("session.reorder must ship the whole sessions section: %+v", frame)
	}
	if slices.ContainsFunc(frame.Ops, func(op contracts.PatchOp) bool {
		return op.Op == contracts.PatchOpReorder
	}) {
		t.Fatalf("session.reorder mixed a reorder op with the whole section: %+v", frame.Ops)
	}

	after, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	afterSessions, known := contracts.DomainValue(after, contracts.DomainSessions)
	if !known {
		t.Fatal("the sessions domain is not readable")
	}
	var afters []contracts.Session
	if err := json.Unmarshal(afterSessions, &afters); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(afters))
	for _, session := range afters {
		ids = append(ids, session.ID)
	}
	// 证伪：宿主希望的新顺序装进一条 reorder op，重放结果与事件后的区段不同。
	replayed, replayErr := contracts.VerifyEntryOps(contracts.DomainSessions, beforeSessions,
		[]contracts.PatchOp{{Domain: contracts.DomainSessions, Op: contracts.PatchOpReorder, IDs: ids}})
	if replayErr != nil {
		t.Logf("replay of the host's reorder was rejected (%v), so the shape cannot carry this branch either", replayErr)
	} else if bytes.Equal(replayed, afterSessions) {
		t.Fatalf("a reorder op expressed the host's group reorder; wire it and drop the whole section")
	}
	encoded, err := frame.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	// 这条分支就是整域帧（它没有 ops），所以改动前后字节相同：2 KiB（R1）在这里
	// **不**成立，原因不是没做，而是排列表达不了行字段（上面已证伪）。会计上界
	// （12 KiB）沿用既有口径，不因为这一轮而上调。
	t.Logf("session.edited (reorder branch): %d B frame; the whole sessions section is %d B; R1 (2048 B) is unmet because a permutation cannot carry groupId/groupOrder",
		encoded, len(afterSessions))
	if encoded > 12<<10 {
		t.Fatalf("session.edited (reorder) is %d B, over its 12 KiB accounting bound", encoded)
	}
	assertPatchSections(t, "session.reorder", view, after)
}

// TestNoPatchKindNamesMetrics 记录 metrics 的现状：它**没有被任何 kind 点名**，因此
// 没有可接的发布点——不是漏了一块代码。
//
// 为什么不是“顺手加上”：Metrics 在 run 结算时被重算（metrics.go 的
// refreshMetricsLocked），要发它就得把 DomainMetrics 加进 run.started/run.finished
// 的域集合；那是改动最高频种类的域契约（每帧都会带 metrics），12 会话夹具下整段
// 14 KB。真要接，得先给这些种类做一次逐域字节账，那是另一件事。
//
// 现状的后果是明确的：客户端上的 metrics 只随整份帧刷新（重连或慢消费者重同步）。
func TestNoPatchKindNamesMetrics(t *testing.T) {
	for kind, domains := range patchDomainTable {
		if slices.Contains(domains, contracts.DomainMetrics) {
			t.Fatalf("kind %q now names metrics; wire the map ops and record its byte account", kind)
		}
	}
	if !slices.Contains(contracts.AllPatchDomains, contracts.DomainMetrics) {
		t.Fatal("metrics left the patch vocabulary, so a full resync could not refresh it either")
	}
	core := patchSitesFixture(t)
	base, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	metrics, known := contracts.DomainValue(base, contracts.DomainMetrics)
	if !known {
		t.Fatal("the metrics domain is not readable")
	}
	t.Logf("metrics: no publish kind names it; section = %d B with 12 sessions and it rides the next full frame", len(metrics))
}
