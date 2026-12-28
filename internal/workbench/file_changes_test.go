package workbench

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestChangeUnknownVersionsCannotOpenOrReuseDiff(t *testing.T) {
	for _, order := range []string{"before", "after", "between"} {
		t.Run(order, func(t *testing.T) {
			s := New(nil, nil)
			defer s.Close()
			first := contracts.Change{ID: "first", ProjectID: "p", Path: "file.go", Status: "modified", OldContent: "one", NewContent: "two"}
			last := contracts.Change{ID: "last", ProjectID: "p", Path: first.Path, Status: "modified", OldContent: "two", NewContent: "three"}
			unknown := contracts.Change{ID: "gap", ProjectID: "p", Path: first.Path, Status: "modified", ContentUnavailable: true}
			rows := []contracts.Change{first, unknown, last}
			switch order {
			case "before":
				rows = rows[1:]
			case "after":
				rows = rows[:2]
			}
			s.Update(contracts.Snapshot{Changes: rows})
			id := rows[0].ID
			s.OpenChange(id)
			if s.TabCount() != 0 || s.diffs[id] != nil || s.canReopenTab("diff", id) {
				t.Fatal("unavailable version became a usable diff")
			}
			ch := s.fileChange(id)
			if ch == nil || ch.OldContent != "" || ch.NewContent != "" || ch.counted {
				t.Fatalf("partial versions leaked into stats: %+v", ch)
			}
		})
	}
}

func TestChangeActiveDiffBecomesUnavailableAndRecovers(t *testing.T) {
	s := New(nil, nil)
	defer s.Close()
	ch := contracts.Change{ID: "live", Path: "file.go", Status: "modified", OldContent: "one", NewContent: "two"}
	s.Update(contracts.Snapshot{Changes: []contracts.Change{ch}})
	s.OpenChange(ch.ID)
	tt := ui.NewTester(s.Body, 480, 240)
	defer tt.Close()
	tt.SetLocale("zh-CN")
	if _, ok := tt.Find("更改详情"); !ok {
		t.Fatalf("missing initial diff: %v", tt.Texts())
	}
	ch.ContentUnavailable, ch.OldContent, ch.NewContent = true, "", ""
	s.Update(contracts.Snapshot{Changes: []contracts.Change{ch}})
	tt.Frame()
	if _, ok := tt.Find("更改详情"); ok || !tt.HasText("差异不可用") || s.diffs[ch.ID] != nil {
		t.Fatalf("stale diff survived unknown body: %v", tt.Texts())
	}
	ch.ContentUnavailable, ch.OldContent, ch.NewContent = false, "a", "b"
	s.Update(contracts.Snapshot{Changes: []contracts.Change{ch}})
	tt.Frame()
	if _, ok := tt.Find("更改详情"); !ok || s.diffs[ch.ID] == nil || s.diffs[ch.ID].New.String() != "b" {
		t.Fatal("active diff did not receive actual content")
	}
	s.Update(contracts.Snapshot{})
	tt.Frame()
	if _, ok := tt.Find("更改详情"); ok || s.diffs[ch.ID] != nil {
		t.Fatal("removed change still shows stale content")
	}
}

func TestChangesViewDistinguishesUnknownAndEmpty(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{320, 960} {
			t.Run(fmt.Sprintf("dark=%t/%d", dark, width), func(t *testing.T) {
				s := New(nil, nil)
				defer s.Close()
				update := func(changes ...contracts.Change) {
					snapshot := contracts.Snapshot{Changes: changes}
					snapshot.Settings.Appearance.Mode = "system"
					s.Update(snapshot)
				}
				ch := contracts.Change{ID: "file", Path: "large.txt", Status: "modified"}
				update(ch)
				s.OpenSurface("changes")
				tt := ui.NewTester(func() {
					theme := ui.LightTheme()
					if dark {
						theme = ui.DarkTheme()
					}
					ui.Current().SetTheme(theme)
					s.Body()
				}, float32(width), 300)
				defer tt.Close()
				tt.SetLocale("zh-CN")
				tt.SetZoom(1.25)
				if !tt.HasText("没有更改") || s.paletteDark != dark {
					t.Fatalf("restored file was not hidden: %v", tt.Texts())
				}
				ch.ContentUnavailable = true
				update(ch)
				tt.Frame()
				if !tt.HasText(ch.Path) || !tt.HasText("差异不可用") || tt.HasText("没有更改") || s.fileChange(ch.ID).counted {
					t.Fatalf("unknown change lost on metadata-only update: %v", tt.Texts())
				}
				if err := tt.Click(ch.Path); err != nil {
					t.Fatal(err)
				}
				if s.TabCount() != 1 {
					t.Fatal("unknown change opened a fabricated diff")
				}
				ch.ContentUnavailable, ch.Status = false, "added"
				update(ch)
				tt.Frame()
				if !tt.HasText(ch.Path) || !tt.HasText("已新增") || tt.HasText("差异不可用") {
					t.Fatalf("zero-byte addition lost: %v", tt.Texts())
				}
				ch.Status = "deleted"
				update(ch)
				tt.Frame()
				if !tt.HasText("已删除") || tt.HasText("已新增") {
					t.Fatalf("stale status after deletion: %v", tt.Texts())
				}
				const longPath = "nested/very-long-directory/uncaptured-file.txt"
				update(ch,
					contracts.Change{ID: "unknown", Path: longPath, Status: "modified", ContentUnavailable: true},
					contracts.Change{ID: "empty", Path: "empty.txt", Status: "added"},
					contracts.Change{ID: "known", Path: "known.txt", Status: "modified", OldContent: "a", NewContent: "b"},
					contracts.Change{ID: "temp", Path: "temp.txt", Status: "added", ContentUnavailable: true},
					contracts.Change{ID: "gone", Path: "temp.txt", Status: "deleted", ContentUnavailable: true},
				)
				tt.Frame()
				if !tt.HasText("已删除") || !tt.HasText("已新增") || !tt.HasText("差异不可用") || !tt.HasText("+1") || tt.HasText("temp.txt") || tt.HasText("+0") {
					t.Fatalf("wrong change summary: %v", tt.Texts())
				}
				if _, ok := tt.AccessByRole(ui.RoleButton, longPath); ok {
					t.Fatal("unavailable changes should not expose an action")
				}
				if dir := os.Getenv("GCODE_CHANGE_EVIDENCE"); dir != "" {
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("changes-%t-%d.png", dark, width)))
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, tt.Image()); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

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

func TestReplyDiffTabsKeepEachRepliesCapturedVersions(t *testing.T) {
	s := New(nil, nil)
	defer s.Close()

	first := contracts.ReplyFileChange{Path: "src/file.go", HasDiff: true, Before: "original", After: "first"}
	second := contracts.ReplyFileChange{Path: first.Path, HasDiff: true, Before: "first", After: "second"}
	s.OpenReplyDiff("first-message", first)
	firstTab := s.tabs[s.active]
	firstDiff := s.diffs[firstTab.id]
	firstDiff.Layout = editor.DiffSplit

	s.OpenReplyDiff("second-message", second)
	secondTab := s.tabs[s.active]
	secondDiff := s.diffs[secondTab.id]
	if s.TabCount() != 2 || firstDiff == secondDiff || secondDiff.Old.String() != "first" || secondDiff.New.String() != "second" {
		t.Fatal("the second reply did not open its own captured versions")
	}

	s.Update(contracts.Snapshot{Changes: []contracts.Change{{
		ID: "current", Path: first.Path, OldContent: "original", NewContent: "later edit",
	}}})
	s.OpenChange("current")
	s.OpenReplyDiff("first-message", first)
	if s.TabCount() != 3 || s.tabs[s.active] != firstTab || s.diffs[firstTab.id] != firstDiff ||
		firstDiff.Layout != editor.DiffSplit || firstDiff.Old.String() != "original" || firstDiff.New.String() != "first" {
		t.Fatal("reopening the first reply replaced its versions, layout or tab")
	}

	s.CloseActive()
	if s.diffs[firstTab.id] != nil || s.diffs[secondTab.id] != secondDiff {
		t.Fatal("closing the reply diff did not release only its own buffers")
	}
}
