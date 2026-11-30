package workbench

import (
	"testing"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui/editor"
)

func TestGroupedChanges(t *testing.T) {
	s := New(nil, nil)
	defer s.Close()
	changes := []contracts.Change{
		{ID: "first", ProjectID: "a", Path: "file.go", OldContent: "one\nkeep\ntwo\n", NewContent: "temp\nkeep\ntwo\n"},
		{ID: "other", ProjectID: "b", Path: "file.go", NewContent: "other\n"},
		{ID: "second", ProjectID: "a", Path: "file.go", OldContent: "temp\nkeep\ntwo\n", NewContent: "one\nkeep\nthree\n"},
	}
	s.Update(contracts.Snapshot{Changes: changes})
	rows := s.groupedChanges()
	if len(rows) != 2 || rows[0].ID != "first" || rows[1].ID != "other" {
		t.Fatalf("unexpected file groups: %+v", rows)
	}
	if added, deleted := rows[0].stats(); added != 1 || deleted != 1 {
		t.Fatalf("net stats = +%d -%d, want +1 -1", added, deleted)
	}
	s.OpenChange("first")
	d := s.diffs["first"]
	if d.Old.String() != changes[0].OldContent || d.New.String() != changes[2].NewContent {
		t.Fatal("diff does not use the first and last file versions")
	}
	if changes[0].NewContent != "temp\nkeep\ntwo\n" {
		t.Fatal("grouping mutated a per-edit record")
	}

	restored := contracts.Change{ID: "restore", ProjectID: "a", Path: "file.go", NewContent: changes[0].OldContent}
	s.Update(contracts.Snapshot{Changes: append(changes, restored)})
	row := s.fileChange("first")
	if added, deleted := row.stats(); added != 0 || deleted != 0 {
		t.Fatalf("restored file stats = +%d -%d", added, deleted)
	}
	d.Layout = editor.DiffSplit
	s.OpenChange("first")
	if s.diffs["first"] != d || d.Layout != editor.DiffSplit {
		t.Fatal("reopening reset the existing diff view")
	}
	if d.New.String() != d.Old.String() {
		t.Fatal("reopened diff still shows the previous file version")
	}
}

func TestUnrelatedSnapshotsReuseNetDiffAndClosedTabReleasesBuffers(t *testing.T) {
	s := New(nil, nil)
	defer s.Close()
	snapshot := contracts.Snapshot{Changes: []contracts.Change{{ID: "first", ProjectID: "p", Path: "f", OldContent: "a\n", NewContent: "a\nb\n", Additions: 1}, {ID: "second", ProjectID: "p", Path: "f", OldContent: "a\nb\n", NewContent: "a\n", Deletions: 1}}}
	s.Update(snapshot)
	row := s.fileChange("first")
	add, del := row.stats()
	if add != 0 || del != 0 {
		t.Fatalf("aggregated net diff = %d/%d", add, del)
	}
	s.OpenChange("first")
	d := s.diffs["first"]
	snapshot.Revision++
	s.Update(snapshot)
	if s.fileChange("first") != row || !row.counted {
		t.Fatal("unrelated snapshot discarded computed aggregate")
	}
	s.OpenChange("first")
	if s.diffs["first"] != d {
		t.Fatal("snapshot replaced an unchanged open diff")
	}
	s.closeTab(0)
	if len(s.diffs) != 0 {
		t.Fatal("closed diff retained buffers")
	}
}
