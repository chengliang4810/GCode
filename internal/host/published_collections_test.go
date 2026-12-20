package host

import (
	"testing"

	"gcode/internal/contracts"
)

func TestBackpressureSnapshotRemembersDeliveredCollectionGeneration(t *testing.T) {
	core := &Host{background: t.Context(), state: contracts.Snapshot{Files: []contracts.File{{ID: "file", Content: "old"}}}}
	ch := observeState(t, core)
	<-ch
	core.state.Files[0].Content = "new"
	for range cap(ch) {
		core.publishLocked(contracts.Event{Kind: "message.delta", Text: "fill queue"})
	}
	core.publishLocked(contracts.Event{Kind: "message.delta", Text: "force recovery"})
	recovered := <-ch
	if recovered.Snapshot == nil || recovered.Snapshot.Files[0].Content != "new" {
		t.Fatal("recovery did not deliver current content")
	}
	core.state.Files[0].Content = "old"
	core.publishLocked(contracts.Event{Kind: contracts.EventSnapshot})
	changed := <-ch
	if changed.FilesUnchanged || changed.Snapshot == nil || len(changed.Snapshot.Files) != 1 || changed.Snapshot.Files[0].Content != "old" {
		t.Fatal("a post-recovery change was omitted using a stale generation")
	}
}

func TestPublishedCollectionsAreOmittedOnlyAfterOwnedDelivery(t *testing.T) {
	core := &Host{background: t.Context(), state: contracts.Snapshot{
		Files: []contracts.File{{ID: "file", Path: "first.txt"}},
	}}
	ch := observeState(t, core)
	publish := func() contracts.Event {
		core.publishLocked(contracts.Event{Kind: contracts.EventSnapshot})
		return <-ch
	}
	first := <-ch
	if first.FilesUnchanged || len(first.Snapshot.Files) != 1 {
		t.Fatal("first delivery was incomplete")
	}
	first.Snapshot.Files[0].Path = "subscriber mutation"
	second := publish()
	if !second.FilesUnchanged || second.Snapshot.Files != nil {
		t.Fatal("unchanged collections were copied again")
	}
	core.state.Files[0].Path = "renamed.txt"
	changed := publish()
	if changed.FilesUnchanged || changed.Snapshot.Files[0].Path != "renamed.txt" {
		t.Fatal("same-length or nested changes were omitted")
	}
	core.state.Files = nil
	removed := publish()
	if removed.FilesUnchanged {
		t.Fatal("collection removal was mistaken for no change")
	}
	for range cap(ch) + 1 {
		core.publishLocked(contracts.Event{Kind: contracts.EventSnapshot})
	}
	recovery := <-ch
	if recovery.Kind != "snapshot" || recovery.FilesUnchanged {
		t.Fatal("backpressure recovery retained partial fields")
	}
}
