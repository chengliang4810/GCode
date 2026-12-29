package host

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/projection"
)

func TestBackpressureSnapshotRebuildsCurrentFiles(t *testing.T) {
	core := &Host{background: t.Context(), state: contracts.Snapshot{Files: []contracts.File{{ID: "file", Path: "first.txt"}}}}
	ch := observeState(t, core)
	first := <-ch
	first.Snapshot.Files[0].Path = "subscriber edit"
	if core.state.Files[0].Path != "first.txt" {
		t.Fatal("host shares file state with a subscriber")
	}
	core.state.Files[0].Path = "updated.txt"
	for range cap(ch) + 1 {
		core.publishLocked(contracts.Event{Kind: contracts.EventMessageDelta})
	}
	recovered := <-ch
	if recovered.Kind != contracts.EventSnapshot || recovered.Snapshot == nil || len(recovered.Snapshot.Files) != 1 || recovered.Snapshot.Files[0].Path != "updated.txt" {
		t.Fatal("missing latest files on recovery")
	}
	recovered.Snapshot.Files[0].Path = "subscriber edit"
	core.publishLocked(contracts.Event{Kind: contracts.EventProjectFilesChanged})
	update := <-ch
	if update.Snapshot != nil || !update.Replaces(contracts.DomainFiles) {
		t.Fatal("expected a file update")
	}
	state, changed, err := projection.FoldEvent(*recovered.Snapshot, update)
	if err != nil || !changed || len(state.Files) != 1 || state.Files[0].Path != "updated.txt" {
		t.Fatalf("files after recovery=%v err=%v", state.Files, err)
	}
	core.state.Files = nil
	core.publishLocked(contracts.Event{Kind: contracts.EventProjectFilesChanged})
	state, changed, err = projection.FoldEvent(state, <-ch)
	if err != nil || !changed || len(state.Files) != 0 {
		t.Fatalf("files after deletion=%v err=%v", state.Files, err)
	}
}
