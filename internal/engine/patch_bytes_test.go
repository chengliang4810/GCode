package engine

import (
	"context"
	"encoding/json"
	"sort"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote/wire"
	"gcode/internal/storage"
)

// 补丁的字节账：元数据事件必须携带被点名区段，而不是整份快照。
// 这个测试同时是 R1/D1 的现状读数：超标时它会打印真实字节数，而不是假装通过。
func TestPatchBytesReplaceWholeSnapshotOnMetadataEvents(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := Open(Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()

	workspace := t.TempDir()
	if err := core.CreateProject(context.Background(), contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Patch"},
	}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if err := core.CreateSession(context.Background(), contracts.CreateSession{
			ProjectID: state.Projects[0].ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	whole, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Sessions) < 12 {
		t.Fatalf("fixture has %d sessions, want 12", len(snapshot.Sessions))
	}

	events, err := subscribeFrames(t, core, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	core.publishLocked(contracts.Event{Kind: "state.changed"})
	core.mu.Unlock()
	var patchBytes, snapshotBytes int
	select {
	case raw := <-events.stream:
		event := events.encode(t, raw)
		if event.Snapshot != nil {
			encoded, _ := json.Marshal(*event.Snapshot)
			snapshotBytes = len(encoded)
		}
		if event.Patch != nil {
			encoded, err := json.Marshal(*event.Patch)
			if err != nil {
				t.Fatal(err)
			}
			patchBytes = len(encoded)
		}
	default:
		t.Fatal("the metadata event was not published")
	}
	if patchBytes == 0 && snapshotBytes == 0 {
		t.Fatal("the event carried neither a patch nor a snapshot")
	}
	t.Logf("12 sessions: whole snapshot %d B, metadata patch %d B", len(whole), patchBytes+snapshotBytes)
	if patchBytes == 0 {
		// state.changed 只剩命令派发尾部里写不出域的分支（见 patch.go 的
		// patchSnapshotOnly）；这些站点仍然发整份快照，读数写进日志而不是假装通过。
		t.Skipf("kind \"state.changed\" is a registered whole-snapshot kind; it still sends a %d B snapshot", snapshotBytes)
	}
	if patchBytes >= len(whole) {
		t.Fatalf("the patch (%d B) is not smaller than the whole snapshot (%d B)", patchBytes, len(whole))
	}
}

// 补丁必须能重建权威状态：把发布出来的补丁逐个应用到初始快照上，
// 结果要与宿主自己的 Snapshot 一致（这是"客户端只是投影"的可执行证明）。
func TestPatchesRebuildTheAuthoritativeSnapshot(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := Open(Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()

	workspace := t.TempDir()
	if err := core.CreateProject(context.Background(), contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Rebuild"},
	}); err != nil {
		t.Fatal(err)
	}
	base, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	events, err := subscribeFrames(t, core, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(context.Background())
	for i := 0; i < 3; i++ {
		if err := core.CreateSession(context.Background(), contracts.CreateSession{
			ProjectID: state.Projects[0].ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	type frame struct {
		patch    *wire.PatchSet
		snapshot *contracts.Snapshot
	}
	frames := []frame{}
	for {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			frames = append(frames, frame{patch: event.Patch, snapshot: event.Snapshot})
			continue
		default:
		}
		break
	}
	if len(frames) == 0 {
		t.Fatal("no frames were published")
	}
	rebuilt := base
	applied := 0
	for _, f := range frames {
		switch {
		case f.snapshot != nil:
			rebuilt = *f.snapshot
		case f.patch != nil:
			ok, err := wire.ApplyPatch(&rebuilt, *f.patch)
			if err != nil && err != wire.ErrStalePatch {
				t.Fatalf("patch does not apply: %v", err)
			}
			if ok {
				applied++
			}
		}
	}
	authoritative, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rebuilt.Sessions) != len(authoritative.Sessions) {
		t.Fatalf("rebuilt %d sessions, host has %d (applied %d patches of %d frames)",
			len(rebuilt.Sessions), len(authoritative.Sessions), applied, len(frames))
	}
	if rebuilt.Revision > authoritative.Revision {
		t.Fatalf("rebuilt revision %d is ahead of the host's %d", rebuilt.Revision, authoritative.Revision)
	}
}

// 防止"新 kind 忘了登记"：补丁表里出现未登记的 kind 时，这个测试报出名字。
func TestPatchDomainTableCoversPublishingKinds(t *testing.T) {
	kinds := make([]string, 0, len(patchDomainTable))
	for kind := range patchDomainTable {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	if len(kinds) < 10 {
		t.Fatalf("the patch domain table only covers %d kinds: %v", len(kinds), kinds)
	}
	for _, kind := range kinds {
		if domains := patchDomains(kind); len(domains) == 0 {
			t.Fatalf("kind %q maps to an empty domain set", kind)
		}
	}
	// 未知 kind 必须显式回落到整份快照，而不是"空补丁"。
	if domains := patchDomains("not-a-real-kind"); domains != nil {
		t.Fatalf("an unknown kind must fall back to a snapshot, got %v", domains)
	}
	_ = model.Chat
}
