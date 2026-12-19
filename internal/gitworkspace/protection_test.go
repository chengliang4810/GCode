package gitworkspace

import (
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
)

func TestWorktreeProtection(t *testing.T) {
	project := testRepository(t)
	write(t, project, "tracked", "original")
	write(t, project, ".gitignore", "secret\n")
	git(t, project, "add", "-A")
	git(t, project, "commit", "-m", "base")
	path := filepath.Join(t.TempDir(), "中文 worktree")
	git(t, project, "worktree", "add", "-b", "feat/test", "--", path, "main")
	tree := contracts.Worktree{Path: path, Branch: "feat/test", BaseRef: "main"}
	expect := func(tree contracts.Worktree, want contracts.WorktreeProtection) {
		t.Helper()
		state, err := State(t.Context(), project, tree)
		if err != nil || state.Protection != want || state.Head == "" {
			t.Fatalf("protection: got %+v, %v, want %q", state, err, want)
		}
	}
	expect(contracts.Worktree{Path: project}, contracts.WorktreePrimary)
	expect(contracts.Worktree{Path: path}, contracts.WorktreeExternal)
	expect(tree, "")
	git(t, project, "worktree", "lock", path)
	expect(tree, contracts.WorktreeLocked)
	git(t, project, "worktree", "unlock", path)
	write(t, path, "secret", "secret")
	expect(tree, contracts.WorktreeDirty)
	if err := os.Remove(filepath.Join(path, "secret")); err != nil {
		t.Fatal(err)
	}
	write(t, path, "new file", "new")
	expect(tree, contracts.WorktreeDirty)
	if err := os.Remove(filepath.Join(path, "new file")); err != nil {
		t.Fatal(err)
	}
	git(t, path, "update-index", "--assume-unchanged", "tracked")
	write(t, path, "tracked", "updated")
	expect(tree, contracts.WorktreeDirty)
	git(t, path, "update-index", "--no-assume-unchanged", "tracked")
	expect(tree, contracts.WorktreeDirty)
	git(t, path, "add", "tracked")
	expect(tree, contracts.WorktreeDirty)
	git(t, path, "commit", "-m", "unmerged")
	expect(tree, contracts.WorktreeUnmerged)
	git(t, project, "merge", "--ff-only", "feat/test")
	expect(tree, "")
}
