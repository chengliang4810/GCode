package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestWorkspaceSearchBudgetsContentWithoutLosingNameMatches(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"first.txt", "last-needle.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("abcdefgh"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	core := &Engine{state: contracts.Snapshot{Projects: []contracts.Project{{ID: "p", Path: dir}}, Files: []contracts.File{{ID: "one", ProjectID: "p", Name: "first.txt", Path: "first.txt"}, {ID: "two", ProjectID: "p", Name: "last-needle.txt", Path: "last-needle.txt"}}}}
	got, err := core.searchWorkspace(t.Context(), contracts.WorkspaceSearchRequest{Query: "needle"}, 4, time.Second)
	if err != nil || !got.Truncated || len(got.Files) != 1 || got.Files[0].FileID != "two" {
		t.Fatalf("budget hid names or failed to expose partial results: %+v %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := core.SearchWorkspace(ctx, contracts.WorkspaceSearchRequest{Query: "needle"}); err != context.Canceled {
		t.Fatalf("caller cancellation lost: %v", err)
	}
}

func TestWorkspaceSearchFiltersHiddenPathSegments(t *testing.T) {
	core := &Engine{state: contracts.Snapshot{Files: []contracts.File{
		{ID: "visible", Path: "notes/report.txt", Name: "report.txt"},
		{ID: "hidden-parent", Path: ".private/report.txt", Name: "report.txt"},
		{ID: "nested-hidden", Path: "notes/.private/report.txt", Name: "report.txt"},
		{ID: "windows-hidden", Path: `notes\.private\report.txt`, Name: "report.txt"},
		{ID: "hidden-name", Path: "notes/.report", Name: ".report"},
		{ID: "dotted-name", Path: "notes.v2/report.txt", Name: "report.txt"},
	}}}
	for _, include := range []bool{false, true} {
		result, err := core.SearchWorkspace(t.Context(), contracts.WorkspaceSearchRequest{
			Query: "report", NamesOnly: true, IncludeHidden: include,
		})
		want := 2
		if include {
			want = 6
		}
		if err != nil || len(result.Files) != want {
			t.Fatalf("IncludeHidden=%v: %+v, %v", include, result.Files, err)
		}
	}
}
