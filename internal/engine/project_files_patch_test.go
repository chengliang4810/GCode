package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
)

func TestProjectFilesChangedPublishesProjectStateOnSuccessAndFailure(t *testing.T) {
	tests := []struct {
		name       string
		wantStatus contracts.LoadStatus
	}{
		{name: "successful empty scan", wantStatus: contracts.LoadReady},
		{name: "failed empty scan", wantStatus: contracts.LoadError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			core := projectFilesTestCore(t)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			projectPath := t.TempDir()
			if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: projectPath}}); err != nil {
				t.Fatal(err)
			}
			waitForProjectFiles(t, core)
			events, err := subscribeFrames(t, core, ctx)
			if err != nil {
				t.Fatal(err)
			}
			initial := events.next(t)
			if initial.Snapshot == nil {
				t.Fatal("subscription did not open with a full snapshot")
			}
			view := *initial.Snapshot
			if test.wantStatus == contracts.LoadError {
				if err := os.Remove(projectPath); err != nil {
					t.Fatal(err)
				}
			}
			if err := core.RefreshProjectFiles(ctx, contracts.RefreshProjectFiles{ID: view.Projects[0].ID}); err != nil {
				t.Fatal(err)
			}
			patch := awaitProjectFilesPatch(t, ctx, events, &view)
			if patch.Patch == nil {
				t.Fatal("project.files.changed did not carry a typed patch")
			}
			if test.wantStatus == contracts.LoadError && len(patch.Patch.Ops) == 0 && len(patch.Patch.Domains) == 0 {
				t.Fatal("missing diagnostic update")
			}
			state, err := core.Snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(view.Projects, state.Projects) || !reflect.DeepEqual(view.Files, state.Files) || !reflect.DeepEqual(view.RepoRefs, state.RepoRefs) {
				t.Fatalf("project patch did not rebuild the host projection: view projects=%+v files=%+v refs=%+v; host projects=%+v files=%+v refs=%+v", view.Projects, view.Files, view.RepoRefs, state.Projects, state.Files, state.RepoRefs)
			}
			if len(state.Projects) != 1 || state.Projects[0].FilesState != test.wantStatus {
				t.Fatalf("scan status = %+v, want %s", state.Projects, test.wantStatus)
			}
			if test.wantStatus == contracts.LoadError && state.Projects[0].FilesError == "" {
				t.Fatal("failed empty scan lost its diagnostic")
			}
			assertProjectFilesPatchDoesNotTouchConversations(t, *patch.Patch)
		})
	}
}

func TestProjectFilesChangedPublishesRealGitAndRepoRefs(t *testing.T) {
	repository := temporaryGitRepository(t)
	core := projectFilesTestCore(t)
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: repository}}); err != nil {
		t.Fatal(err)
	}
	state := waitForProjectFiles(t, core)
	if len(state.Projects) != 1 || !state.Projects[0].GitDetected {
		t.Fatalf("initial scan did not detect Git: %+v", state.Projects)
	}
	project := state.Projects[0]
	scope := contracts.RepoRefScope{ProjectID: project.ID, TargetID: "local", RepoPath: repository}
	core.mu.Lock()
	otherScope := contracts.RepoRefScope{ProjectID: "other-project", TargetID: "local", RepoPath: filepath.Join(t.TempDir(), "other")}
	core.state.RepoRefs = map[string]contracts.RepoRefs{
		scope.Key():      {Scope: scope, State: contracts.LoadReady, Rows: []contracts.RepoRef{{Name: "stale", Current: true}}, Generation: 1},
		otherScope.Key(): {Scope: otherScope, State: contracts.LoadReady, Rows: []contracts.RepoRef{{Name: "other", Current: true}}, Generation: 1},
	}
	core.mu.Unlock()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("subscription did not open with a full snapshot")
	}
	view := *initial.Snapshot
	core.mu.Lock()
	core.startProjectFilesLocked(project)
	core.mu.Unlock()
	patch := awaitProjectFilesPatch(t, ctx, events, &view)
	if patch.Patch == nil {
		t.Fatal("Git scan did not carry a typed patch")
	}
	if projectPatchContainsDomain(patch.Patch.Domains, contracts.DomainRepoRefs) {
		t.Fatalf("Git scan shipped the complete repoRefs map: %+v", patch.Patch.Domains)
	}
	if !projectPatchContainsOpDomain(patch.Patch.Ops, contracts.DomainRepoRefs) {
		t.Fatalf("Git scan did not carry a repoRefs map op: %+v", patch.Patch.Ops)
	}
	state, err = core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(view.Projects, state.Projects) || !reflect.DeepEqual(view.RepoRefs, state.RepoRefs) {
		t.Fatalf("Git patch did not rebuild project/repo refs: view projects=%+v refs=%+v; host projects=%+v refs=%+v", view.Projects, view.RepoRefs, state.Projects, state.RepoRefs)
	}
	if !state.Projects[0].GitDetected || state.Projects[0].Branch != "main" || len(state.Projects[0].Worktrees) != 1 {
		t.Fatalf("real Git projection was not published: %+v", state.Projects[0])
	}
	if len(state.RepoRefs[scope.Key()].Rows) == 0 || state.RepoRefs[scope.Key()].Rows[0].Name == "stale" {
		t.Fatalf("real Git refs were not refreshed: %+v", state.RepoRefs[scope.Key()])
	}
	assertProjectFilesPatchDoesNotTouchConversations(t, *patch.Patch)
}

func awaitProjectFilesPatch(t *testing.T, ctx context.Context, events *frameStream, view *contracts.Snapshot) wire.Frame {
	t.Helper()
	for {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			if event.Snapshot != nil {
				*view = *event.Snapshot
				continue
			}
			if event.Kind != "project.files.changed" {
				continue
			}
			if event.Patch == nil {
				t.Fatalf("project.files.changed shipped a full snapshot")
			}
			if _, err := wire.ApplyPatch(view, *event.Patch); err != nil {
				t.Fatalf("apply project.files.changed patch: %v", err)
			}
			return event
		case <-ctx.Done():
			t.Fatalf("project.files.changed was not published: %v", ctx.Err())
		}
	}
}

func assertProjectFilesPatchDoesNotTouchConversations(t *testing.T, patch wire.PatchSet) {
	t.Helper()
	for _, domain := range patch.Domains {
		if domain.Domain == contracts.DomainSessions || domain.Domain == contracts.DomainMessages {
			t.Fatalf("project.files.changed shipped conversation domain %s", domain.Domain)
		}
	}
	for _, op := range patch.Ops {
		if op.Domain == contracts.DomainSessions || op.Domain == contracts.DomainMessages {
			t.Fatalf("project.files.changed shipped conversation op %s", op.Domain)
		}
	}
}

func projectPatchContainsDomain(domains []wire.DomainPatch, want contracts.Domain) bool {
	for _, domain := range domains {
		if domain.Domain == want {
			return true
		}
	}
	return false
}

func projectPatchContainsOpDomain(ops []wire.PatchOp, want contracts.Domain) bool {
	for _, op := range ops {
		if op.Domain == want {
			return true
		}
	}
	return false
}
