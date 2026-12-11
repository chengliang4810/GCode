package main

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestProjectRowsUseRegisteredProjectsAndLatestVisibleConversation(t *testing.T) {
	newer := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	older := newer.Add(-time.Hour)
	state := contracts.Snapshot{
		Projects: []contracts.Project{
			{ID: "unused", Path: `D:\work\Empty`},
			{ID: "books", Name: "Books", Path: "/srv/books"},
		},
		Sessions: []contracts.Session{
			{ID: "older", ProjectID: "books", Title: "Review model", Pinned: true, UpdatedAt: older},
			{ID: "newer", ProjectID: "books", Title: "Check Tests", Unread: true, UpdatedAt: newer},
			{ID: "side", ProjectID: "books", SideChat: true, UpdatedAt: newer},
			{ID: "archived", ProjectID: "books", Archived: true, UpdatedAt: newer},
			{ID: "loose", Title: "General", UpdatedAt: older},
		},
		Messages: map[string][]contracts.Message{
			"newer": {
				{Role: "assistant", Blocks: []contracts.Block{
					{Kind: "reasoning", Text: "Private reasoning"},
					{Kind: "text", Text: "  测试通过。\n\t已检查主路径。  "},
				}},
				{Role: "assistant", Blocks: []contracts.Block{{Kind: "tool", Text: "Internal tool output"}}},
			},
			"older": {{Role: "user", Blocks: []contracts.Block{{Kind: "text", Text: "Old pinned conversation"}}}},
		},
	}
	rows := projectRows(state)
	if len(rows) != 3 {
		t.Fatalf("project rows = %+v", rows)
	}
	books := rows[0]
	if books.ID != "books" || !books.Unread || books.Latest.ID != "newer" || !books.Updated.Equal(newer) {
		t.Fatalf("latest project = %+v", books)
	}
	if len(books.Sessions) != 2 || books.Sessions[0].ID != "older" {
		t.Fatalf("project conversation order = %+v", books.Sessions)
	}
	if books.Preview != "测试通过。 已检查主路径。" ||
		!slices.Equal(books.MosaicTitles, []string{"Check Tests", "Review model"}) {
		t.Fatalf("project preview=%q mosaic=%q", books.Preview, books.MosaicTitles)
	}
	if rows[1].ID != unassignedProjectID || rows[2].Name != "Empty" || len(rows[2].Sessions) != 0 {
		t.Fatalf("unassigned/empty projects = %+v", rows[1:])
	}
	if rows[1].Preview != "General" || rows[2].Preview != "" || len(rows[2].MosaicTitles) != 0 {
		t.Fatalf("projects without message bodies = %+v", rows[1:])
	}
	a := newApp()
	a.link.mirror.state = state
	a.projectQuery.Set("  TESTS ")
	if matched := a.visibleProjects(); len(matched) != 1 || matched[0].ID != "books" {
		t.Fatalf("project search matched %+v", matched)
	}
}

func TestProjectMosaicUsesNineNewestTitles(t *testing.T) {
	rows := make([]sessionRow, 0, 12)
	for _, hour := range []int{0, 5, 8, 7, 10, 3, 4, 6, 9, 2, 1, 11} {
		rows = append(rows, sessionRow{
			ID: strconv.Itoa(hour), Title: strconv.Itoa(hour),
			Updated: time.Date(2026, 12, 1, hour, 0, 0, 0, time.UTC),
		})
	}
	want := []string{"11", "10", "9", "8", "7", "6", "5", "4", "3"}
	if got := projectMosaicTitles(rows); !slices.Equal(got, want) {
		t.Fatalf("mosaic titles = %q, want %q", got, want)
	}
}

func TestProjectPreviewClipsLongUnicodeBodyWithoutSplittingRunes(t *testing.T) {
	text := compactPreview(strings.Repeat("测", 300))
	if want := strings.Repeat("测", 240) + "…"; text != want {
		t.Fatalf("preview = %q, want %q", text, want)
	}
}
