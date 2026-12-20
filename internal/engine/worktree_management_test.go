package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/storage"
)

func openRetentionHost(t *testing.T, home string) *Engine {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := Open(Options{Storage: store})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	return core
}

func TestWorktreeManagementAndCleanup(t *testing.T) {
	home := t.TempDir()
	core := openRetentionHost(t, home)
	root := temporaryGitRepository(t)
	ctx := t.Context()
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	tree, err := core.CreateWorktree(ctx, contracts.WorktreeCreateRequest{ProjectID: project.ID, Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if tree.BaseRef != "main" || tree.StorageRootID == "" || !tree.ReleasedAt.IsZero() {
		t.Fatalf("managed tree: %+v", tree)
	}
	if err := gitworkspace.ValidateManaged(core.storage, tree, root); err != nil {
		t.Fatal(err)
	}
	var target contracts.WorktreeRemoveRequest
	check := func(reason contracts.WorktreeProtection, sessions int) contracts.Worktree {
		t.Helper()
		rows, err := core.ListWorktrees(ctx, contracts.WorktreeListRequest{ProjectID: project.ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 || rows[0].Protection != contracts.WorktreePrimary || rows[1].Worktree.ID != tree.ID || rows[1].Protection != reason || len(rows[1].Sessions) != sessions {
			t.Fatalf("want %q with %d sessions, got %+v", reason, sessions, rows)
		}
		target = contracts.WorktreeRemoveRequest{ProjectID: project.ID, WorktreeID: tree.ID, Head: rows[1].Head}
		return rows[1].Worktree
	}
	check("", 0)
	protected := func(req contracts.WorktreeRemoveRequest) {
		t.Helper()
		if err := core.RemoveWorktree(ctx, req); err == nil {
			t.Fatalf("removed protected worktree %+v", req)
		}
		if _, err := os.Stat(filepath.Join(tree.Path, "tracked.txt")); err != nil {
			t.Fatal(err)
		}
	}
	protected(contracts.WorktreeRemoveRequest{ProjectID: project.ID, WorktreeID: project.Worktrees[0].ID, Head: target.Head})
	protected(contracts.WorktreeRemoveRequest{ProjectID: project.ID, WorktreeID: tree.ID, Head: "stale"})
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openRetentionHost(t, home)
	check("", 0)
	now := time.Now().UTC().Truncate(time.Second)
	session := func(name string) string {
		core.mu.Lock()
		defer core.mu.Unlock()
		s := newTestSession(t, core, project.ID, name)
		row := &core.state.Sessions[core.state.SessionIndex(s.ID)]
		row.WorktreeID, row.CWD, row.Branch = tree.ID, tree.Path, tree.Branch
		if err := core.persistLocked(s.ID); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	first, second := session("First"), session("Second")
	check(contracts.WorktreeInUse, 2)
	protected(target)
	for _, id := range []string{first, second} {
		core.mu.Lock()
		err = core.deleteConversationsLocked([]string{id}, now)
		core.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if id == first {
			if got := check(contracts.WorktreeInUse, 1); !got.ReleasedAt.IsZero() {
				t.Fatalf("released a shared tree: %+v", got)
			}
			protected(target)
		}
	}
	if got := check("", 0); !got.ReleasedAt.Equal(now) {
		t.Fatalf("missing release time: %+v", got)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openRetentionHost(t, home)
	core.scanAutoArchive(now.Add(90 * 24 * time.Hour))
	if got := check("", 0); !got.ReleasedAt.Equal(now) {
		t.Fatalf("lost release time: %+v", got)
	}
	core.mu.Lock()
	core.state.Settings.General.WorktreeCleanupAfter = "2d"
	core.mu.Unlock()
	core.scanAutoArchive(now.Add(48*time.Hour - time.Second))
	check("", 0)
	file := filepath.Join(tree.Path, "untracked.txt")
	if err := os.WriteFile(file, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	due := now.Add(48 * time.Hour)
	core.scanAutoArchive(due)
	check(contracts.WorktreeDirty, 0)
	protected(target)
	runGitTest(t, tree.Path, "add", "untracked.txt")
	runGitTest(t, tree.Path, "-c", "user.email=test@example.invalid", "-c", "user.name=Test", "commit", "-m", "local")
	core.scanAutoArchive(due)
	check(contracts.WorktreeUnmerged, 0)
	protected(target)
	runGitTest(t, root, "merge", "--ff-only", tree.Branch)
	runGitTest(t, root, "worktree", "lock", tree.Path)
	core.scanAutoArchive(due)
	check(contracts.WorktreeLocked, 0)
	runGitTest(t, root, "worktree", "unlock", tree.Path)
	core.scanAutoArchive(due)
	if _, err := os.Stat(tree.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retained eligible tree: %v", err)
	}
	if branch := runGitTest(t, root, "rev-parse", "--verify", tree.Branch); branch != target.Head {
		t.Fatalf("linked branch changed: %s", branch)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openRetentionHost(t, home)
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(state.Projects[0].Worktrees, func(w contracts.Worktree) bool { return w.ID == tree.ID }) {
		t.Fatalf("tree remained after restart: %+v", state.Projects[0].Worktrees)
	}
}

func TestWorktreeCleanupRejectsRecreatedCheckout(t *testing.T) {
	core := openRetentionHost(t, t.TempDir())
	project := temporaryGitRepository(t)
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: project}}); err != nil {
		t.Fatal(err)
	}
	id := waitForProjectFiles(t, core).Projects[0].ID
	tree, err := core.CreateWorktree(t.Context(), contracts.WorktreeCreateRequest{ProjectID: id, Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	head := runGitTest(t, tree.Path, "rev-parse", "HEAD")
	core.mu.Lock()
	core.state.Settings.General.WorktreeCleanupAfter = "1d"
	core.worktreesLocked().Release([]contracts.Session{{WorktreeID: tree.ID}}, time.Now().Add(-48*time.Hour))
	core.mu.Unlock()
	runGitTest(t, project, "worktree", "remove", "--", tree.Path)
	runGitTest(t, project, "worktree", "add", "--", tree.Path, tree.Branch)
	core.scanAutoArchive(time.Now())
	if err := core.RemoveWorktree(t.Context(), contracts.WorktreeRemoveRequest{ProjectID: id, WorktreeID: tree.ID, Head: head}); err == nil {
		t.Fatal("removed an external checkout that reused the old path")
	}
	rows, err := core.ListWorktrees(t.Context(), contracts.WorktreeListRequest{ProjectID: id})
	if err != nil || len(rows) != 2 || rows[1].Protection != contracts.WorktreeExternal || rows[1].Worktree.ID == tree.ID {
		t.Fatalf("external checkout lost: %+v, %v", rows, err)
	}
}

func TestWorktreeConcurrentCreationPreservesOwnership(t *testing.T) {
	home := t.TempDir()
	core := openRetentionHost(t, home)
	root := temporaryGitRepository(t)
	ctx := t.Context()
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
		t.Fatal(err)
	}
	id := waitForProjectFiles(t, core).Projects[0].ID
	type result struct {
		tree contracts.Worktree
		err  error
	}
	results := make(chan result, 3)
	for range cap(results) {
		go func() {
			tree, err := core.CreateWorktree(ctx, contracts.WorktreeCreateRequest{ProjectID: id, Base: "main"})
			results <- result{tree, err}
		}()
	}
	created := make(map[string]contracts.Worktree)
	for range cap(results) {
		r := <-results
		if r.err != nil {
			t.Error(r.err)
			continue
		}
		created[r.tree.ID] = r.tree
	}
	if len(created) != cap(results) {
		t.Fatalf("distinct checkouts: %+v", created)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := openRetentionHost(t, home)
	rows, err := restarted.ListWorktrees(ctx, contracts.WorktreeListRequest{ProjectID: id})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(created)+1 {
		t.Fatalf("checkouts after restart: %+v", rows)
	}
	for _, row := range rows {
		if row.Protection == contracts.WorktreePrimary {
			continue
		}
		got := row.Worktree
		want, ok := created[got.ID]
		if !ok || got.Path != want.Path || got.BaseRef != "main" || got.StorageRootID == "" || got.StorageRootID != want.StorageRootID {
			t.Fatalf("worktree ownership after restart: %+v, wanted %+v", got, want)
		}
		delete(created, got.ID)
	}
	if len(created) != 0 {
		t.Fatalf("missing worktrees: %+v", created)
	}
}

func TestWorktreeManualCreationRollsBackOnFailedCommit(t *testing.T) {
	core := openRetentionHost(t, t.TempDir())
	root := temporaryGitRepository(t)
	ctx := t.Context()
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
		t.Fatal(err)
	}
	id := waitForProjectFiles(t, core).Projects[0].ID
	blockProjectIndex(t, core)
	tree, err := core.CreateWorktree(ctx, contracts.WorktreeCreateRequest{ProjectID: id, Base: "main"})
	if err == nil || tree.ID != "" {
		t.Fatalf("accepted checkout on failed persist: %+v (%v)", tree, err)
	}
	repo, err := gitworkspace.Inspect(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.Trees) != 1 || len(repo.Refs) != 1 {
		t.Fatalf("unexpected checkout after failure: %+v", repo)
	}
	snapshot, err := core.Snapshot(ctx)
	if err != nil || len(snapshot.Projects[0].Worktrees) != 1 {
		t.Fatalf("host state after failure: %+v (%v)", snapshot.Projects, err)
	}
}
