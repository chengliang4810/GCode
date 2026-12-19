package engine

// 本文件是元数据事件补丁的门禁测试：
//   - 种类覆盖：publishLocked 的每个真实 kind 都必须登记域，或被明确列入
//     snapshot-only 白名单（带原因），否则新增发布点会退回整份快照而无人察觉。
//   - 字节：R1 单事件 ≤ 2 KiB、R2 单轮 10 事件 ≤ 64 KiB（§3.5 验收）。
//   - scope：非本会话的正文不得出现在补丁里。
//   - 幂等：把补丁序列应用到初始快照后，Sessions/Messages/Runs 与权威快照一致。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote/wire"
)

// publishedKinds 是 `publishLocked` 在 internal/engine 里的全部静态事件种类，
// 由交付时的一次 grep 得出（每个站点用自己的 kind 声明它改了哪些区段）：
//
//	grep -rn "publishLocked(" internal/engine/*.go | grep -v _test
//
// TestPatchKindCoverage 还会扫描源文件，因此这张表过期不会让门禁失效。
var publishedKinds = []string{
	"attachments.imported",
	"automation.definitions.changed",
	"automation.due",
	"automation.runs.changed",
	"catalog.changed",
	"context.compacting",
	"context.compaction.finished",
	"device.changed",
	"file.read",
	"git.refs.changed",
	"goal.changed",
	"hook.finished",
	"input.requested",
	"message.changed",
	"message.delta",
	"model.request.recorded",
	"model.retry.updated",
	"project.files.changed",
	"providers.changed",
	"queue.changed",
	"run.failed",
	"run.finished",
	"run.started",
	"run.stopping",
	"session.created",
	"session.deleted",
	"session.edited",
	"session.forked",
	"session.groups.changed",
	"session.naming.failed",
	"session.updated",
	"settings.changed",
	"state.changed",
	"storage.changed",
	"storage.unavailable",
	"subagent.finished",
	"subagent.started",
	"task.changed",
	"terminal.changed",
	"terminal.closed",
	"terminal.created",
	"terminal.exited",
	"terminal.resized",
	"user.resources.changed",
}

// forwardedPublishedKinds 是 `publishLocked(contracts.Event{Kind: variable})`
// 的真实取值：background.go 原样转发命令名，goal 命令统一落到 goal.changed。
var forwardedPublishedKinds = []string{
	"background.install",
	"background.adjust",
	"background.remove",
	"goal.changed",
}

func TestPatchKindCoverage(t *testing.T) {
	registered := make([]string, 0, len(patchDomainTable))
	for kind := range patchDomainTable {
		registered = append(registered, kind)
	}
	for kind, reason := range patchSnapshotOnly {
		if strings.TrimSpace(reason) == "" {
			t.Fatalf("%s ships whole snapshots without a reason", kind)
		}
	}
	described := append(slices.Clone(registered), keys(patchSnapshotOnly)...)
	described = append(described, keys(patchEmptyDomains)...)
	// 空域集合只允许出现在 patchEmptyDomains 登记过的种类上，且每条都要写原因。
	for _, kind := range keys(patchEmptyDomains) {
		if strings.TrimSpace(patchEmptyDomains[kind]) == "" {
			t.Fatalf("%q publishes no section without a reason", kind)
		}
		domains := patchDomains(kind)
		if domains == nil || len(domains) != 0 {
			t.Fatalf("%q must publish a delta that names no section, got %v", kind, domains)
		}
		if _, ok := patchDomainTable[kind]; ok {
			t.Fatalf("%q is listed twice: once with sections and once without", kind)
		}
	}

	kinds := slices.Clone(publishedKinds)
	kinds = append(kinds, forwardedPublishedKinds...)
	kinds = append(kinds, sourcePublishedKinds(t)...)
	sort.Strings(kinds)
	kinds = slices.Compact(kinds)
	for _, kind := range kinds {
		if !slices.Contains(described, kind) {
			t.Fatalf("kind %q has no patch domain and no snapshot-only reason: register it in patch.go", kind)
		}
	}
	// 映射表里的域必须都能被 contracts.ApplyPatch 应用，否则客户端会拒绝补丁。
	for kind, domains := range patchDomainTable {
		for _, domain := range domains {
			if !slices.Contains(contracts.AllPatchDomains, domain) {
				t.Fatalf("kind %q names domain %q, which no applier accepts", kind, domain)
			}
		}
	}
	// 一张表只允许登记一次：既登记域又登记“整份快照”是矛盾声明。
	for _, kind := range registered {
		if _, ok := patchSnapshotOnly[kind]; ok {
			t.Fatalf("kind %q is both patched and snapshot-only", kind)
		}
	}
}

func keys(entries map[string]string) []string {
	out := make([]string, 0, len(entries))
	for key := range entries {
		out = append(out, key)
	}
	return out
}

// sourcePublishedKinds 从引擎源码里取出
// `publishLocked(contracts.Event{...Kind: "..."}` 与
// 发布点漏登记。
//
// （project.files.changed 与 settings.changed），只看 publishLocked 会让走这条入口
// 的站点整片逃出覆盖门禁。
func sourcePublishedKinds(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`(?:publishLocked|tx\.commit)\(contracts\.Event\{[^)]*?Kind:\s*"([^"]+)"`)
	var kinds []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(path.Join(".", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range pattern.FindAllStringSubmatch(string(source), -1) {
			kinds = append(kinds, match[1])
		}
	}
	if len(kinds) < 30 {
		t.Fatalf("source scan found only %d published kinds; the scan stopped matching", len(kinds))
	}
	return kinds
}

// TestPatchKindCoverageSeesNewPublishSites 证明扫描本身能发现新站点：显式声明域
// 的站点、残留的兜底站点、以及本次改造新增的 kind 都必须出现在扫描结果里。
func TestPatchKindCoverageSeesNewPublishSites(t *testing.T) {
	found := sourcePublishedKinds(t)
	for _, kind := range []string{
		"run.finished",
		"automation.definitions.changed", "automation.due", "automation.runs.changed",
		"catalog.changed", "run.stopping",
		"terminal.changed", "user.resources.changed",
	} {
		if !slices.Contains(found, kind) {
			t.Fatalf("source scan missed %q, so a new site could escape the coverage gate", kind)
		}
	}
	for _, kind := range []string{
		"session.created", "session.forked", "session.edited", "session.deleted",
		"session.groups.changed", "queue.changed", "settings.changed", "device.changed",
		"state.changed",
	} {
		if !slices.Contains(found, kind) {
			t.Fatalf("mutations no longer publish %q", kind)
		}
	}
}

type patchFrameSize struct {
	kind  string
	bytes int
}

// TestPatchTurnStaysWithinByteGates 跑一轮真实 mock 会话，逐帧量 R1/R2。
func TestPatchTurnStaysWithinByteGates(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done: inspected the project and kept the change small.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{
		Text: "Summarize the workspace.", ModelID: "goal/model", ProjectID: state.Projects[0].ID,
	}}); err != nil {
		t.Fatal(err)
	}

	var frames []patchFrameSize
	var total int
	for done := false; !done; {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			switch {
			case event.Patch != nil:
				encoded, err := event.Patch.Bytes()
				if err != nil {
					t.Fatal(err)
				}
				if encoded > 2048 {
					t.Fatalf("R1: %s patch is %d B, over the 2 KiB gate", event.Kind, encoded)
				}
				total += encoded
				frames = append(frames, patchFrameSize{event.Kind, encoded})
			case event.Snapshot != nil:
				// 整份快照只允许出现在 patchSnapshotOnly 登记过的种类上：
				// 未登记的 kind 退回快照意味着这个发布点漏登记了补丁域。
				reason, known := patchSnapshotOnly[event.Kind]
				if !known {
					t.Fatalf("kind %q still published a whole snapshot; register its domains in patch.go", event.Kind)
				}
				encoded, err := json.Marshal(event.Snapshot)
				if err != nil {
					t.Fatal(err)
				}
				total += len(encoded)
				frames = append(frames, patchFrameSize{event.Kind + " (snapshot: " + reason + ")", len(encoded)})
			}
			if event.Kind == "run.finished" {
				done = true
			}
		case <-ctx.Done():
			t.Fatalf("turn did not settle: %v; frames=%+v", ctx.Err(), frames)
		}
	}
	if len(frames) == 0 {
		t.Fatal("the turn published no typed deltas")
	}
	// R2 以 10 个事件为一轮的口径；本轮超过 10 个时只算前 10 个。
	first := frames[:min(len(frames), 10)]
	window := 0
	for _, item := range first {
		window += item.bytes
	}
	if window > 65536 {
		t.Fatalf("R2: first %d frames total %d B, over the 64 KiB gate: %+v", len(first), window, first)
	}
	slices.SortFunc(frames, func(a, b patchFrameSize) int { return b.bytes - a.bytes })
	t.Logf("R1/R2: %d frames, first %d = %d B, turn total = %d B, largest = %s=%d B",
		len(frames), len(first), window, total, frames[0].kind, frames[0].bytes)
	for _, item := range frames {
		t.Logf("  %-30s %4d B", item.kind, item.bytes)
	}
}

// TestPatchScopeKeepsConversationBodiesInsideTheirSubscription 断言补丁与整份
// 快照遵守同一条 scope 规则：别人的正文、目标都不出现。
func TestPatchScopeKeepsConversationBodiesInsideTheirSubscription(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	for range 2 {
		if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
			t.Fatal(err)
		}
	}
	first, second := core.state.Sessions[0].ID, core.state.Sessions[1].ID
	storeTestMessage(t, core, first, "first viewer's private body")
	storeTestMessage(t, core, second, "second viewer's private body")
	core.mu.Lock()
	if index := core.sessionIndex(second); index >= 0 {
		core.state.Sessions[index].Goal = &contracts.SessionGoal{ID: "goal", Objective: "second viewer's goal"}
	}
	core.mu.Unlock()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	firstEvents, err := subscribeFrames(t, core, ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	secondEvents, err := subscribeFrames(t, core, ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	firstEvents.next(t)
	secondEvents.next(t)

	core.mu.Lock()
	core.publishLocked(contracts.Event{Kind: "run.finished", SessionID: second})
	core.mu.Unlock()

	frame := firstEvents.next(t)
	if frame.Patch == nil {
		t.Fatalf("run.finished must publish a typed delta: %+v", frame)
	}
	raw, err := json.Marshal(*frame.Patch)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	if strings.Contains(body, "second viewer's private body") {
		t.Fatalf("another conversation's body leaked into the delta: %s", body)
	}
	if strings.Contains(body, "second viewer's goal") {
		t.Fatalf("another conversation's goal leaked into the delta: %s", body)
	}
	if !strings.Contains(body, "first viewer's private body") {
		t.Fatalf("the subscriber's own conversation is missing from the delta: %s", body)
	}
	// 同一个事件对另一个订阅者必须包含它自己的正文：scope 过滤是逐订阅者的。
	other := secondEvents.next(t)
	if other.Patch == nil {
		t.Fatalf("run.finished must publish a typed delta: %+v", other)
	}
	otherRaw, err := json.Marshal(*other.Patch)
	if err != nil {
		t.Fatal(err)
	}
	otherBody := string(otherRaw)
	if !strings.Contains(otherBody, "second viewer's private body") ||
		strings.Contains(string(otherBody), "first viewer's private body") {
		t.Fatalf("the second subscriber did not get its own scope: %s", otherBody)
	}
}

// TestPatchSequenceRebuildsAuthoritativeState 是“补丁能重建权威状态”的核心断言：
// 订阅者从初始快照出发，只应用补丁，最终 Sessions/Messages/Runs 与快照相同。
func TestPatchSequenceRebuildsAuthoritativeState(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Both checks passed.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	scope := core.state.Sessions[0].ID
	// 先订阅再发送：初始帧是权威快照，之后每一帧都是增量。
	events, err := subscribeFrames(t, core, ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{
		SessionID: scope, Text: "Check the workspace.", ModelID: "goal/model", ProjectID: state.Projects[0].ID,
	}}); err != nil {
		t.Fatal(err)
	}
	applied := 0
	for done := false; !done; {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			switch {
			case event.Patch != nil:
				if _, err := contracts.ApplyPatch(&view, *event.Patch); err != nil {
					t.Fatalf("apply %s delta: %v", event.Kind, err)
				}
				applied++
			case event.Snapshot != nil:
				view = *event.Snapshot
			}
			if event.Kind == "run.finished" {
				done = true
			}
		case <-ctx.Done():
			t.Fatalf("turn did not settle: %v", ctx.Err())
		}
	}
	if applied == 0 {
		t.Fatal("no delta reached the subscriber")
	}
	authoritative, err := core.Snapshot(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if diff := comparePatchView(view, authoritative); diff != "" {
		t.Fatalf("replayed deltas diverge from the authoritative snapshot: %s", diff)
	}
}

func comparePatchView(rebuilt, authoritative contracts.Snapshot) string {
	type comparable struct {
		Sessions []contracts.Session
		Messages map[string][]contracts.Message
		Runs     []contracts.Run
	}
	left, err := json.Marshal(comparable{rebuilt.Sessions, rebuilt.Messages, rebuilt.Runs})
	if err != nil {
		return err.Error()
	}
	right, err := json.Marshal(comparable{authoritative.Sessions, authoritative.Messages, authoritative.Runs})
	if err != nil {
		return err.Error()
	}
	if string(left) == string(right) {
		return ""
	}
	return fmt.Sprintf("rebuilt=%s authoritative=%s", left, right)
}

// TestPublishSelectsOnlyChangedSections 是 G1 的确定性一半：元数据发布不克隆快照。
func TestPublishSelectsOnlyChangedSections(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	events, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	<-events
	for range 20 {
		core.mu.Lock()
		core.publishLocked(contracts.Event{Kind: "run.finished"})
		core.mu.Unlock()
		event := <-events
		update, ok := event.Update.(*contracts.Sections)
		if !ok || event.Snapshot != nil || !slices.Equal(update.Domains, patchDomains("run.finished")) || len(update.State.Projects) != 0 || len(update.State.Files) != 0 || len(update.State.Models) != 0 {
			t.Fatalf("unexpected local update %T domains %+v", event.Update, update)
		}
	}
}

type frameStream struct {
	stream  <-chan contracts.Event
	encoder wire.Encoder
}

func subscribeFrames(t *testing.T, core *Engine, ctx context.Context, ids ...string) (*frameStream, error) {
	t.Helper()
	stream, err := core.Subscribe(ctx, ids...)
	if err != nil {
		return nil, err
	}
	return &frameStream{stream: stream}, nil
}

func (s *frameStream) encode(t *testing.T, event contracts.Event) wire.Frame {
	t.Helper()
	frame, err := s.encoder.Encode(event)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func (s *frameStream) next(t *testing.T) wire.Frame {
	t.Helper()
	select {
	case event, ok := <-s.stream:
		if !ok {
			t.Fatal("subscription closed")
		}
		return s.encode(t, event)
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for event")
	}
	return wire.Frame{}
}
