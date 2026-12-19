package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func openRetentionHost(t *testing.T, home string, local bool) *Engine {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := Open(Options{Storage: store, LocalDesktop: local})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	return core
}

func TestWorktreeManagementAndCleanup(t *testing.T) {
	home := t.TempDir()
	core := openRetentionHost(t, home, false)
	root := temporaryGitRepository(t)
	ctx := t.Context()
	if err := core.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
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
	if err := core.managedWorktreeLocation(tree, root); err != nil {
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
	core = openRetentionHost(t, home, false)
	check("", 0)
	now := time.Now().UTC().Truncate(time.Second)
	session := func(name string) string {
		core.mu.Lock()
		defer core.mu.Unlock()
		s := newTestSession(t, core, project.ID, name)
		row := &core.state.Sessions[core.sessionIndex(s.ID)]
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
	core = openRetentionHost(t, home, false)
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
	core = openRetentionHost(t, home, false)
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(state.Projects[0].Worktrees, func(w contracts.Worktree) bool { return w.ID == tree.ID }) {
		t.Fatalf("tree remained after restart: %+v", state.Projects[0].Worktrees)
	}
}

func TestWorktreeCleanupRejectsRecreatedCheckout(t *testing.T) {
	core := openRetentionHost(t, t.TempDir(), false)
	project := temporaryGitRepository(t)
	if err := core.Execute(t.Context(), contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: project}}); err != nil {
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
	core.releaseWorktreeLocked(contracts.Session{WorktreeID: tree.ID}, time.Now().Add(-48*time.Hour))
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
