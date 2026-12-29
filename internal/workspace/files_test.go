package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func searchFiles(ctx context.Context, f *Files, state *contracts.Snapshot, req contracts.WorkspaceSearchRequest) (contracts.WorkspaceSearchResult, error) {
	return f.Search(ctx, IndexFiles(state, req), req)
}
func searchBudget(ctx context.Context, f *Files, state *contracts.Snapshot, req contracts.WorkspaceSearchRequest, budget int64, timeout time.Duration) (contracts.WorkspaceSearchResult, error) {
	return f.search(ctx, IndexFiles(state, req), req, budget, timeout)
}

func TestWorkspaceReadsRespectCredentialPolicy(t *testing.T) {
	t.Parallel()
	core := &Files{config: t.TempDir()}
	var state contracts.Snapshot
	project := contracts.Project{ID: "p", Path: core.config}
	if err := os.Mkdir(filepath.Join(project.Path, "notes"), 0700); err != nil {
		t.Fatal(err)
	}
	const text = "ordinary test fixture"
	protected := contracts.File{ID: "protected", ProjectID: project.ID, Path: "connection.json", Name: "connection.json"}
	ordinary := contracts.File{ID: "ordinary", ProjectID: project.ID, Path: "notes/connection.json", Name: "connection.json"}
	files := []contracts.File{protected, ordinary}
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(project.Path, filepath.FromSlash(file.Path)), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state = contracts.Snapshot{Projects: []contracts.Project{project}, Files: files}
	command := contracts.ChangeFile{Action: contracts.FileOpen}
	if result, err := core.Change(command, project, protected, true); err == nil || result.Updated {
		t.Fatal("editor did not reject the protected file")
	}
	if result, err := core.Change(command, project, ordinary, true); err != nil || !result.Updated || result.File.Content != text {
		t.Fatalf("editor did not read the ordinary file: %v", err)
	}
	result, err := searchFiles(t.Context(), core, &state, contracts.WorkspaceSearchRequest{Query: "ordinary"})
	if err != nil || len(result.Content) != 1 || result.Content[0].FileID != ordinary.ID {
		t.Fatalf("expected only the ordinary text match, got %d matches: %v", len(result.Content), err)
	}
}

func TestWorkspaceReadsSkipFinalSymlinks(t *testing.T) {
	t.Parallel()
	core := &Files{config: t.TempDir()}
	var state contracts.Snapshot
	project := contracts.Project{ID: "p", Path: t.TempDir()}
	if err := os.WriteFile(filepath.Join(project.Path, "document.txt"), []byte("ordinary document"), 0600); err != nil {
		t.Fatal(err)
	}
	entry := contracts.File{ID: "indexed", ProjectID: project.ID, Path: "indexed.txt", Name: "indexed.txt"}
	if err := os.Symlink("document.txt", filepath.Join(project.Path, entry.Path)); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	state = contracts.Snapshot{Projects: []contracts.Project{project}, Files: []contracts.File{entry}}
	if result, err := core.Change(contracts.ChangeFile{Action: contracts.FileOpen}, project, entry, true); err == nil || result.Updated {
		t.Fatal("editor followed a final symlink in the index")
	}
	result, err := searchFiles(t.Context(), core, &state, contracts.WorkspaceSearchRequest{Query: "document"})
	if err != nil || len(result.Content) != 0 {
		t.Fatalf("search followed a final symlink or failed: %d matches, %v", len(result.Content), err)
	}
}

func TestWorkspaceSearchReadsHostFilenamesFromProjectIndex(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("a literal backslash requires a non-Windows filename")
	}
	core := &Files{config: t.TempDir()}
	var state contracts.Snapshot
	project := contracts.Project{ID: "p", Path: t.TempDir()}
	const name = `host\filename.txt`
	if err := os.WriteFile(filepath.Join(project.Path, name), []byte("indexed text"), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := Scan(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	state = contracts.Snapshot{Projects: []contracts.Project{project}, Files: files}
	result, err := searchFiles(t.Context(), core, &state, contracts.WorkspaceSearchRequest{Query: "indexed"})
	if err != nil || len(result.Content) != 1 || result.Content[0].Path != name {
		t.Fatalf("expected a text match for the native filename, got %+v: %v", result.Content, err)
	}
}

func TestWorkspaceSearchBudgetsContentWithoutLosingNameMatches(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"first.txt", "last-needle.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("abcdefgh"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	core := &Files{config: t.TempDir()}
	state := contracts.Snapshot{
		Projects: []contracts.Project{{ID: "p", Path: dir}},
		Files: []contracts.File{
			{ID: "one", ProjectID: "p", Name: "first.txt", Path: "first.txt"},
			{ID: "two", ProjectID: "p", Name: "last-needle.txt", Path: "last-needle.txt"},
		},
	}
	got, err := searchBudget(t.Context(), core, &state, contracts.WorkspaceSearchRequest{Query: "needle"}, 4, time.Second)
	if err != nil || !got.Truncated || len(got.Files) != 1 || got.Files[0].FileID != "two" {
		t.Fatalf("budget hid names or failed to expose partial results: %+v %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := searchFiles(ctx, core, &state, contracts.WorkspaceSearchRequest{Query: "needle"}); err != context.Canceled {
		t.Fatalf("caller cancellation lost: %v", err)
	}
}

func TestWorkspaceSearchIndexBorrowsPublishedFiles(t *testing.T) {
	state := contracts.Snapshot{
		Revision: 1,
		Projects: []contracts.Project{{ID: "p", Path: "original"}},
		Files:    []contracts.File{{ProjectID: "p", ID: "first", Path: "first.go"}},
	}
	req := contracts.WorkspaceSearchRequest{ProjectID: "p", NamesOnly: true, Query: "first"}
	index := IndexFiles(&state, req)
	if len(index.files) != 1 || &index.files[0] != &state.Files[0] || index.roots != nil {
		t.Fatal("name search must capture the file slice without rebuilding the index under the host lock")
	}
	req.NamesOnly = false
	content := IndexFiles(&state, req)
	state.Projects[0].Path = "changed"
	state.Files = []contracts.File{{ProjectID: "p", ID: "second", Path: "second.go"}}
	state.Revision++
	if content.roots["p"] != "original" || content.files[0].ID != "first" || content.revision != 1 {
		t.Fatal("content search lost its original revision, files or project root")
	}
}

func TestWorkspaceSearchFiltersHiddenPathSegments(t *testing.T) {
	core := &Files{config: t.TempDir()}
	state := contracts.Snapshot{Files: []contracts.File{
		{ID: "visible", Path: "notes/report.txt", Name: "report.txt"},
		{ID: "hidden-parent", Path: ".private/report.txt", Name: "report.txt"},
		{ID: "nested-hidden", Path: "notes/.private/report.txt", Name: "report.txt"},
		{ID: "windows-hidden", Path: `notes\.private\report.txt`, Name: "report.txt"},
		{ID: "hidden-name", Path: "notes/.report", Name: ".report"},
		{ID: "dotted-name", Path: "notes.v2/report.txt", Name: "report.txt"},
	}}
	for _, include := range []bool{false, true} {
		result, err := searchFiles(t.Context(), core, &state, contracts.WorkspaceSearchRequest{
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

func TestWorkspaceSearchStreamsOnlyIndexedAuthorizedFiles(t *testing.T) {
	core := &Files{config: t.TempDir()}
	var state contracts.Snapshot
	dir := t.TempDir()
	project := contracts.Project{ID: "p", Path: filepath.Join(dir, "workspace")}
	if err := os.Mkdir(project.Path, 0700); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.CommandContext(t.Context(), "git", "-C", project.Path, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %s %v", output, err)
	}
	for name, data := range map[string]string{
		".gitignore": "ignored.txt\n", "ignored.txt": "needle", "node_modules/x": "needle", "target/y": "needle",
		"one.txt": "needle", "two.txt": "line one\nNEEDLE:second\nneedle third", ".private/hide": "needle",
		"binary.dat": "needle\x00blocked", "invalid.txt": "needle\xff", "empty.txt": "",
	} {
		path := filepath.Join(project.Path, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	protected := filepath.Join(core.config, "connection.json")
	if err := os.WriteFile(protected, []byte("needle protected"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(protected, filepath.Join(project.Path, "alias.txt")); err != nil {
		t.Fatal(err)
	}
	files, err := Scan(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project.Path, "after-index.txt"), []byte("needle stale index"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "outside.txt"), []byte("needle outside"), 0600); err != nil {
		t.Fatal(err)
	}
	other := contracts.Project{ID: "other", Path: dir}
	files = append(files,
		contracts.File{ProjectID: project.ID, ID: "escape", Path: "../outside.txt", Kind: "file"},
		contracts.File{ProjectID: other.ID, ID: "other", Path: "outside.txt", Kind: "file"},
	)
	state = contracts.Snapshot{Revision: 17, Projects: []contracts.Project{project, other}, Files: files}
	t.Setenv("PATH", "")
	t.Setenv("RIPGREP_CONFIG_PATH", filepath.Join(dir, "outside.txt"))
	request := contracts.WorkspaceSearchRequest{ProjectID: "p", Query: "needle", MatchesPerFile: 1}
	got, err := searchFiles(t.Context(), core, &state, request)
	if err != nil || got.Revision != 17 || len(got.Content) != 2 || got.Content[0].Path != "one.txt" || got.Content[1].Path != "two.txt" || got.Content[1].Line != 2 || got.Content[1].Text != "NEEDLE:second" {
		t.Fatalf("authorized results=%+v error=%v", got, err)
	}
	request.IncludeHidden = true
	request.MatchesPerFile = 0
	got, err = searchFiles(t.Context(), core, &state, request)
	if err != nil || len(got.Content) != 4 || got.Content[0].Path != ".private/hide" || got.Content[3].Line != 3 {
		t.Fatalf("hidden results=%+v error=%v", got, err)
	}
	request.ProjectID = "other"
	got, err = searchFiles(t.Context(), core, &state, request)
	if err != nil || len(got.Content) != 1 || got.Content[0].FileID != "other" {
		t.Fatalf("cross-project results=%+v error=%v", got, err)
	}
}

func TestWorkspaceSearchReportsOriginalUTF8OffsetsAndMatchesLiteralText(t *testing.T) {
	core := &Files{config: t.TempDir()}
	var state contracts.Snapshot
	p := contracts.Project{ID: "p", Path: t.TempDir()}
	files := []contracts.File{{ID: "a", ProjectID: "p", Path: "a.txt"}, {ID: "b", ProjectID: "p", Path: "b.txt"}}
	for name, text := range map[string]string{"a.txt": "no match\r\n前言K尾", "b.txt": "first\n\n中.* -e:literal\nKk"} {
		if err := os.WriteFile(filepath.Join(p.Path, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state = contracts.Snapshot{Projects: []contracts.Project{p}, Files: files}
	for _, tc := range []struct {
		query, path             string
		line, start, end, count int
	}{
		{"k", "a.txt", 2, 6, 9, 2},
		{"尾", "a.txt", 2, 9, 12, 1},
		{"\r", "a.txt", 1, 8, 9, 1},
		{".*", "b.txt", 3, 3, 5, 1},
		{"-e:literal", "b.txt", 3, 6, 16, 1},
		{"中.*", "b.txt", 3, 0, 5, 1},
	} {
		got, err := searchFiles(t.Context(), core, &state, contracts.WorkspaceSearchRequest{ProjectID: "p", Query: tc.query})
		if err != nil || len(got.Content) != tc.count {
			t.Fatalf("%q: %+v %v", tc.query, got, err)
		}
		first := got.Content[0]
		if first.Path != tc.path || first.Line != tc.line || first.Column != tc.start || len(first.Ranges) == 0 || first.Ranges[0] != (contracts.MatchRange{Start: tc.start, End: tc.end}) {
			t.Errorf("%q: %+v", tc.query, first)
		}
	}
	for _, q := range []string{"尾\nfirst", "no\x00match", "missing"} {
		got, err := searchFiles(t.Context(), core, &state, contracts.WorkspaceSearchRequest{ProjectID: "p", Query: q})
		if err != nil || len(got.Content) != 0 {
			t.Fatalf("%q: %+v %v", q, got, err)
		}
	}
}

func TestWorkspaceSearchPreservesFileBoundariesAndReadLimits(t *testing.T) {
	core := &Files{config: t.TempDir()}
	var state contracts.Snapshot
	p := contracts.Project{ID: "p", Path: t.TempDir()}
	state.Projects = []contracts.Project{p}
	const name = "big.txt"
	line := "hit" + strings.Repeat("a", workspaceSearchFileBytes-3)
	if err := os.WriteFile(filepath.Join(p.Path, name), []byte(line+"invisible"), 0600); err != nil {
		t.Fatal(err)
	}
	state.Files = []contracts.File{{ID: "large", ProjectID: p.ID, Path: name}}
	req := contracts.WorkspaceSearchRequest{Query: "hit"}
	got, err := searchFiles(t.Context(), core, &state, req)
	if err != nil || !got.Truncated || len(got.Content) != 1 || got.Content[0].Text != line {
		t.Fatalf("large line: %v, matches=%d, truncated=%v", err, len(got.Content), got.Truncated)
	}
	req.Query = "invisible"
	if got, err := searchFiles(t.Context(), core, &state, req); err != nil || len(got.Content) != 0 || !got.Truncated {
		t.Fatalf("per-file byte limit: %v, matches=%d, truncated=%v", err, len(got.Content), got.Truncated)
	}
	req.Query = "hit"
	if got, err := searchBudget(t.Context(), core, &state, req, 3, workspaceSearchTimeout); err != nil || len(got.Content) != 1 || got.Content[0].Text != "hit" || !got.Truncated {
		t.Fatalf("total byte limit: %v, matches=%d, truncated=%v", err, len(got.Content), got.Truncated)
	}
	req.Query = "invisible"
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, err := searchFiles(ctx, core, &state, req); err != context.DeadlineExceeded {
		t.Fatalf("caller deadline lost: %v", err)
	}
}

func TestWorkspaceSearchKeepsNamesWhenContentBudgetOrDeadlineIsReached(t *testing.T) {
	core := &Files{config: t.TempDir()}
	var state contracts.Snapshot
	p := contracts.Project{ID: "p", Path: t.TempDir()}
	for _, name := range []string{"hit-1", "hit-2"} {
		if err := os.WriteFile(filepath.Join(p.Path, name), []byte(strings.Repeat("hit\n", 2000)), 0600); err != nil {
			t.Fatal(err)
		}
		state.Files = append(state.Files, contracts.File{ID: name, ProjectID: p.ID, Name: name, Path: name, Kind: "file"})
	}
	state.Projects = []contracts.Project{p}
	req := contracts.WorkspaceSearchRequest{Query: "hit", ContentLimit: 1}
	for _, duration := range []time.Duration{0, workspaceSearchTimeout} {
		got, err := searchBudget(t.Context(), core, &state, req, workspaceSearchBytes, duration)
		want := 0
		if duration > 0 {
			want = 1
		}
		if err != nil || len(got.Files) != 2 || len(got.Content) != want || !got.Truncated {
			t.Fatalf("%v: %+v %v", duration, got, err)
		}
	}
	req.FileLimit = 1
	req.NamesOnly = true
	got, err := searchBudget(t.Context(), core, &state, req, 0, 0)
	if err != nil || len(got.Files) != 1 || len(got.Content) != 0 || !got.Truncated {
		t.Fatalf("names=%+v %v", got, err)
	}
}
