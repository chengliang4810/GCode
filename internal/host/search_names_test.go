package host

import (
	"context"
	"slices"
	"sync"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/workspace"
)

func TestSearchWorkspaceNamesProjectBounds(t *testing.T) {
	core := &Host{Files: &workspace.Files{}}
	core.state.Revision = 42
	core.state.Files = []contracts.File{
		{ProjectID: "b", ID: "b1", Path: "file.go"},
		{ProjectID: "a", ID: "hidden", Path: "src/.secret/file.go"},
		{ProjectID: "a", ID: "dir", Path: "File", Kind: "directory"},
		{ProjectID: "b", ID: "b2", Path: "other/file.go"},
		{ProjectID: "a", ID: "a1", Path: "src/File.go"},
		{ProjectID: "a", ID: "a2", Path: "last/file.go"},
		{ProjectID: "b", ID: "b3", Path: "end/file.go"},
	}
	for _, tc := range []struct {
		project, query    string
		limit             int
		hidden, truncated bool
		want              []string
	}{
		{"a", "file", 1, false, true, []string{"dir"}},
		{"a", "LAST", 1, false, false, []string{"a2"}},
		{"a", "absent", 1, false, false, nil},
		{"a", "file", 3, false, false, []string{"dir", "a1", "a2"}},
		{"a", "", 2, true, true, []string{"hidden", "dir"}},
		{"b", "file", 3, false, false, []string{"b1", "b2", "b3"}},
		{"", "file", 4, false, true, []string{"b1", "dir", "b2", "a1"}},
		{"missing", "file", 1, false, false, nil},
	} {
		req := contracts.WorkspaceSearchRequest{ProjectID: tc.project, Query: tc.query, NamesOnly: true, FileLimit: tc.limit, IncludeHidden: tc.hidden}
		got, err := core.SearchWorkspace(t.Context(), req)
		var ids []string
		for _, match := range got.Files {
			ids = append(ids, match.FileID)
		}
		if err != nil || got.Revision != 42 || got.Truncated != tc.truncated || !slices.Equal(ids, tc.want) || len(got.Content) != 0 {
			t.Fatalf("request=%+v, result=%+v err=%v, want IDs %v truncated=%v", req, got, err, tc.want, tc.truncated)
		}
	}

	req := contracts.WorkspaceSearchRequest{ProjectID: "a", NamesOnly: true, IncludeHidden: true}
	if _, err := core.SearchWorkspace(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	// A new list can have the same revision, length and project at the old start.
	core.state.Files = slices.Clone(core.state.Files)
	core.state.Files[0] = contracts.File{ID: "new", ProjectID: "a", Path: "new.go"}
	core.state.Files[6] = contracts.File{ID: "tail", ProjectID: "a", Path: "tail.go"}
	got, err := core.SearchWorkspace(t.Context(), req)
	if err != nil || len(got.Files) != 6 || got.Files[0].FileID != "new" || got.Files[5].FileID != "tail" {
		t.Fatalf("stale file bounds: %+v err=%v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := core.SearchWorkspace(ctx, req); err != context.Canceled {
		t.Fatalf("canceled search: %v", err)
	}
}

func TestSearchWorkspaceNamesConcurrentReplacement(t *testing.T) {
	core := &Host{Files: &workspace.Files{}}
	files := []contracts.File{
		{ProjectID: "b", ID: "other", Path: "file"},
		{ProjectID: "a", ID: "first", Path: "file"},
		{ProjectID: "a", ID: "second", Path: "file"},
	}
	core.state.Files = files
	var group sync.WaitGroup
	for _, project := range []string{"a", "b", "", "a"} {
		group.Go(func() {
			req := contracts.WorkspaceSearchRequest{ProjectID: project, NamesOnly: true, Query: "file"}
			for range 200 {
				got, err := core.SearchWorkspace(t.Context(), req)
				want := files
				if got.Revision%2 != 0 {
					want = []contracts.File{files[2], files[1], files[0]}
				}
				var ids []string
				for _, f := range want {
					if project == "" || project == f.ProjectID {
						ids = append(ids, f.ID)
					}
				}
				if err != nil || len(got.Files) != len(ids) {
					t.Errorf("project %q: %+v err=%v", project, got, err)
					return
				}
				for i, id := range ids {
					if got.Files[i].FileID != id {
						t.Errorf("project %q: %+v want %v", project, got, ids)
						return
					}
				}
			}
		})
	}
	for range 200 {
		core.mu.Lock()
		core.state.Files = slices.Clone(core.state.Files)
		slices.Reverse(core.state.Files)
		core.state.Revision++
		core.mu.Unlock()
	}
	group.Wait()
}
