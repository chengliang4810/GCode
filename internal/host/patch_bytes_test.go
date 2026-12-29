package host

import (
	"context"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/projection"
	"gcode/internal/remote/wire"
	"gcode/internal/storage"
)

func TestPatchBytesReplaceWholeSnapshotOnMetadataEvents(t *testing.T) {
	core := patchSitesFixture(t)
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	id := state.Projects[0].ID
	event, bytes, whole := patchSiteFrame(t, core, contracts.EventProjectsChanged, func() {
		if err := core.RenameProject(t.Context(), contracts.RenameProject{ID: id, Name: "Renamed"}); err != nil {
			t.Fatal(err)
		}
	})
	expectDomains(t, event, []contracts.Domain{contracts.DomainProjects})
	checkPatchSiteBudget(t, string(event.Kind), bytes, whole)
	rebuilt, changed, err := projection.FoldEvent(state, event.Native())
	if err != nil || !changed || event.ResourceID != id || rebuilt.Projects[0].Name != "Renamed" || len(rebuilt.Sessions) != 12 {
		t.Fatalf("rename patch: id=%s changed=%t err=%v project=%q sessions=%d", event.ResourceID, changed, err, rebuilt.Projects[0].Name, len(rebuilt.Sessions))
	}
}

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
