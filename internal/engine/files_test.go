package engine

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func newWorkspaceFileTestEngine(t *testing.T) *Engine {
	t.Helper()
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return &Engine{storage: store}
}

func TestWorkspaceReadsRespectCredentialPolicy(t *testing.T) {
	t.Parallel()
	core := newWorkspaceFileTestEngine(t)
	project := contracts.Project{ID: "p", Path: core.storage.ConfigDirectory()}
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
	core.state = contracts.Snapshot{Projects: []contracts.Project{project}, Files: files}
	command := contracts.Command{Kind: "file.open"}
	if result, err := core.executeFileCommand(command, project, protected, true); err == nil || result.updated {
		t.Fatal("editor did not reject the protected file")
	}
	if result, err := core.executeFileCommand(command, project, ordinary, true); err != nil || !result.updated || result.file.Content != text {
		t.Fatalf("editor did not read the ordinary file: %v", err)
	}
	result, err := core.SearchWorkspace(t.Context(), contracts.WorkspaceSearchRequest{Query: "ordinary"})
	if err != nil || len(result.Content) != 1 || result.Content[0].FileID != ordinary.ID {
		t.Fatalf("expected only the ordinary text match, got %d matches: %v", len(result.Content), err)
	}
}

func TestWorkspaceReadsSkipFinalSymlinks(t *testing.T) {
	t.Parallel()
	core := newWorkspaceFileTestEngine(t)
	project := contracts.Project{ID: "p", Path: t.TempDir()}
	if err := os.WriteFile(filepath.Join(project.Path, "document.txt"), []byte("ordinary document"), 0600); err != nil {
		t.Fatal(err)
	}
	entry := contracts.File{ID: "indexed", ProjectID: project.ID, Path: "indexed.txt", Name: "indexed.txt"}
	if err := os.Symlink("document.txt", filepath.Join(project.Path, entry.Path)); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	core.state = contracts.Snapshot{Projects: []contracts.Project{project}, Files: []contracts.File{entry}}
	if result, err := core.executeFileCommand(contracts.Command{Kind: "file.open"}, project, entry, true); err == nil || result.updated {
		t.Fatal("editor followed a final symlink in the index")
	}
	result, err := core.SearchWorkspace(t.Context(), contracts.WorkspaceSearchRequest{Query: "document"})
	if err != nil || len(result.Content) != 0 {
		t.Fatalf("search followed a final symlink or failed: %d matches, %v", len(result.Content), err)
	}
}

func TestWorkspaceSearchReadsHostFilenamesFromProjectIndex(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("a literal backslash requires a non-Windows filename")
	}
	core := newWorkspaceFileTestEngine(t)
	project := contracts.Project{ID: "p", Path: t.TempDir()}
	const name = `host\filename.txt`
	if err := os.WriteFile(filepath.Join(project.Path, name), []byte("indexed text"), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := collectProjectFiles(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	core.state = contracts.Snapshot{Projects: []contracts.Project{project}, Files: files}
	result, err := core.SearchWorkspace(t.Context(), contracts.WorkspaceSearchRequest{Query: "indexed"})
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
	core := newWorkspaceFileTestEngine(t)
	core.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "p", Path: dir}},
		Files: []contracts.File{
			{ID: "one", ProjectID: "p", Name: "first.txt", Path: "first.txt"},
			{ID: "two", ProjectID: "p", Name: "last-needle.txt", Path: "last-needle.txt"},
		},
	}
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
