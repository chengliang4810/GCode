package host

import (
	"context"
	"errors"
	"gcode/internal/gitworkspace"
	workspacefs "gcode/internal/workspace"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/projection"
	"gcode/internal/storage"
)

func projectFilesTestCore(t *testing.T) *Host {
	t.Helper()
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openTestHost(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.Close(); err != nil {
			t.Error(err)
		}
	})
	return core
}

func waitForProjectFiles(t *testing.T, core *Host, sessionIDs ...string) contracts.Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), workspacefs.ProjectScanTimeout)
	defer cancel()
	events, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range events {
		core.mu.Lock()
		pending := len(core.projectScans) > 0
		core.mu.Unlock()
		if pending {
			continue
		}
		state, err := core.Snapshot(ctx, sessionIDs...)
		if err != nil {
			t.Fatal(err)
		}
		loading := false
		for _, project := range state.Projects {
			loading = loading || project.FilesState == contracts.LoadLoading
		}
		if !loading {
			return state
		}
	}
	t.Fatalf("project file loading did not reach a terminal state before the subscription closed: %v", ctx.Err())
	return contracts.Snapshot{}
}

func refreshProjectFilesForTest(t *testing.T, core *Host) {
	t.Helper()
	core.mu.Lock()
	core.startProjectFilesLocked(core.state.Projects[0])
	core.mu.Unlock()
	waitForProjectFiles(t, core)
}

func TestProjectCreationCommitsBeforeBackgroundFileLoading(t *testing.T) {
	core := projectFilesTestCore(t)
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "ready.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	events, err := core.Subscribe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	initial := <-events
	state := *initial.Snapshot
	ctx, cancel := context.WithCancel(t.Context())
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace}}); err != nil {
		cancel()
		t.Fatal(err)
	}
	cancel() // An accepted scan belongs to the host, not the request.
	select {
	case event := <-events:
		state, _, err = projection.FoldEvent(state, event)
	case <-time.After(5 * time.Second):
		t.Fatal("missing registration event")
	}
	if err != nil || len(state.Projects) != 1 || state.Projects[0].FilesState != contracts.LoadLoading {
		t.Fatalf("project creation waited for collection: %+v, %v", state.Projects, err)
	}
	if data, err := os.ReadFile(filepath.Join(core.storage.ConfigDirectory(), "index.json")); err != nil || len(data) == 0 {
		t.Fatalf("project registration was not committed: %v", err)
	}
	settings := state.Settings
	settings.General.Language = "zh-CN"
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal("file loading blocked another core command:", err)
	}
	state = waitForProjectFiles(t, core)
	if len(state.Files) != 1 || state.Projects[0].FilesState != contracts.LoadReady {
		t.Fatalf("background files were not published: %+v, %+v", state.Projects, state.Files)
	}
}

func TestProjectFileLoadingFailureDoesNotRollbackRegistration(t *testing.T) {
	core := projectFilesTestCore(t)
	projectPath := t.TempDir()
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: projectPath}}); err != nil {
		t.Fatal(err)
	}
	waitForProjectFiles(t, core)
	if err := os.Remove(projectPath); err != nil {
		t.Fatal(err)
	}
	refreshProjectFilesForTest(t, core)
	state := waitForProjectFiles(t, core)
	if len(state.Projects) != 1 || len(state.Files) != 0 || state.Projects[0].FilesState != contracts.LoadError || state.Projects[0].FilesError == "" {
		t.Fatalf("scan failure lost the project or its diagnostic: %+v", state.Projects)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Directory: core.storage.ConfigDirectory()})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := openTestHost(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	restored, err := reopened.Snapshot(t.Context())
	if err != nil || len(restored.Projects) != 1 || restored.Projects[0].Path != projectPath {
		t.Fatalf("scan failure registration did not survive restart: %+v %v", restored.Projects, err)
	}
}

func TestProjectFileLoadingCancelsOnDeleteAndShutdown(t *testing.T) {
	for _, action := range []string{"delete", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			core := projectFilesTestCore(t)
			if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir()}}); err != nil {
				t.Fatal(err)
			}
			waitForProjectFiles(t, core)
			core.mu.Lock()
			project := core.state.Projects[0]
			core.scanProjectLocked(project, time.Hour)
			pending := core.projectScans[project.ID]
			core.mu.Unlock()
			if action == "shutdown" {
				if err := core.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				state, _ := core.Snapshot(t.Context())
				if err := core.DeleteProject(t.Context(), contracts.DeleteProject{ID: state.Projects[0].ID}); err != nil {
					t.Fatal(err)
				}
				core.wg.Wait()
				state, _ = core.Snapshot(t.Context())
				if len(state.Projects) != 0 || len(state.Files) != 0 {
					t.Fatal("deleted project reappeared from a late scan")
				}
			}
			core.mu.Lock()
			active := core.projectScans[project.ID]
			core.mu.Unlock()
			if active != nil || pending == nil {
				t.Fatal("inactive project still scanning")
			}
			ctx, cancel := pending.Wait()
			defer cancel()
			if !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatal("scan survived shutdown")
			}
		})
	}
}

func TestProjectFileRefreshDiscardsSupersededResults(t *testing.T) {
	core := projectFilesTestCore(t)
	dir := t.TempDir()
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: dir}}); err != nil {
		t.Fatal(err)
	}
	state := waitForProjectFiles(t, core)
	if err := os.WriteFile(filepath.Join(dir, "current"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	core.scanProjectLocked(state.Projects[0], time.Hour)
	previous := core.projectScans[state.Projects[0].ID]
	core.mu.Unlock()
	if err := core.RefreshProjectFiles(t.Context(), contracts.RefreshProjectFiles{ID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	state = waitForProjectFiles(t, core)
	ctx, cancel := previous.Wait()
	defer cancel()
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("replaced scan was not cancelled")
	}
	if len(state.Files) != 1 || state.Files[0].Path != "current" {
		t.Fatalf("obsolete tree: %+v", state.Files)
	}
}

func TestProjectFileCollectionHonorsGitIgnoredArtifacts(t *testing.T) {
	root := temporaryGitRepository(t)
	for name, text := range map[string]string{
		"tracked.tmp": "tracked content",
		"keep.tmp":    "included by negation",
		"skip.tmp":    "ignored content",
		"source.go":   "package source",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitworkspace.Output(t.Context(), root, "add", "tracked.tmp"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("/output/\n*.tmp\n!keep.tmp\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "output", "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "output", "nested", "artifact"), []byte("large generated tree"), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := workspacefs.Scan(t.Context(), contracts.Project{ID: "fixture", Path: root})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, file := range files {
		found[file.Path] = true
	}
	for _, name := range []string{"source.go", "keep.tmp", "tracked.tmp"} {
		if !found[name] {
			t.Fatalf("dropped included source %q: %+v", name, found)
		}
	}
	for _, name := range []string{"skip.tmp", "output", "output/nested", "output/nested/artifact"} {
		if found[name] {
			t.Fatalf("ignored build artifact entered the tree: %q", name)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := workspacefs.Scan(ctx, contracts.Project{Path: root}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled enumeration returned %v", err)
	}
}

func TestProjectLinkedFileOwnershipDoesNotDependOnBackgroundIndex(t *testing.T) {
	core := projectFilesTestCore(t)
	workspace := t.TempDir()
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace}}); err != nil {
		t.Fatal(err)
	}
	state := waitForProjectFiles(t, core)
	if err := os.WriteFile(filepath.Join(workspace, "source.txt"), []byte("project contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	state, _ = core.Snapshot(t.Context())
	result, err := core.ReadLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: state.Sessions[0].ID, Path: "source.txt"})
	if err != nil || result.File.ReadOnly || result.File.ProjectID != state.Projects[0].ID {
		t.Fatalf("pending index changed project ownership: %+v %v", result, err)
	}
	if err := os.Remove(filepath.Join(workspace, "source.txt")); err != nil {
		t.Fatal(err)
	}
	refreshProjectFilesForTest(t, core)
	state = waitForProjectFiles(t, core)
	if len(state.Files) != 1 || !state.Files[0].Loaded || state.Files[0].Content != "project contents" {
		t.Fatalf("background scan discarded the on-demand editor buffer: %+v", state.Files)
	}
}

func TestProjectFilesOlderScanCannotRemoveManagedCheckout(t *testing.T) {
	core := openRetentionHost(t, t.TempDir())
	ctx := t.Context()
	path := temporaryGitRepository(t)
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: path}}); err != nil {
		t.Fatal(err)
	}
	before := waitForProjectFiles(t, core).Projects[0]
	view := gitworkspace.Observe(before)
	old, err := gitworkspace.Inspect(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := core.CreateWorktree(ctx, contracts.WorktreeCreateRequest{ProjectID: before.ID, Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	waitForProjectFiles(t, core)
	core.mu.Lock()
	applied := view.Apply(old, &core.state)
	core.mu.Unlock()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if applied || len(state.Projects[0].Worktrees) != 2 || state.Projects[0].Worktrees[1] != tree {
		t.Fatalf("older scan lost managed checkout %q: %+v", tree.ID, state.Projects[0].Worktrees)
	}
}
