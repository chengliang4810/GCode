package gitworkspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
)

func readChanges(ctx context.Context, result *contracts.WorktreeStatus, protect bool) error {
	tree := result.Worktree
	args := []string{"status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=none"}
	if protect {
		args = append(args, "--ignored=matching")
	}
	status, err := Output(ctx, tree.Path, args...)
	if err != nil {
		return err
	}
	for entry := range strings.SplitSeq(status, "\x00") {
		if entry == "" {
			continue
		}
		if len(entry) < 4 || entry[2] != ' ' {
			return errors.New("invalid Git status entry")
		}
		result.Dirty = true
		result.TotalChanges++
		if len(result.Changes) < 200 {
			result.Changes = append(result.Changes, contracts.WorktreeChange{Status: entry[:2], Path: entry[3:]})
		}
	}
	if result.Dirty || !protect {
		return nil
	}
	// Assume-unchanged and skip-worktree entries can conceal local edits.
	tracked, err := Output(ctx, tree.Path, "ls-files", "-v", "-z")
	if err != nil {
		return err
	}
	for entry := range strings.SplitSeq(tracked, "\x00") {
		if len(entry) > 0 && entry[0] != 'H' {
			result.Dirty = true
			break
		}
	}
	return nil
}

func sameDirectory(a, b string) bool {
	l, err := os.Stat(a)
	if err != nil || !l.IsDir() {
		return false
	}
	r, err := os.Stat(b)
	return err == nil && os.SameFile(l, r)
}

func State(ctx context.Context, project string, tree contracts.Worktree) (contracts.WorktreeStatus, error) {
	result := contracts.WorktreeStatus{Worktree: tree, Protection: contracts.WorktreeUnavailable}
	info, err := os.Lstat(tree.Path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return result, errors.New("the worktree folder is unavailable")
	}
	identity, err := Output(ctx, tree.Path, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir", "--absolute-git-dir", "--verify", "HEAD")
	paths := strings.Split(identity, "\n")
	if err != nil || len(paths) != 4 || !sameDirectory(paths[0], tree.Path) {
		return result, errors.New("the checkout root has changed")
	}
	common, admin := paths[1], paths[2]
	result.Head = paths[3]
	if err := readChanges(ctx, &result, tree.BaseRef != ""); err != nil {
		return result, err
	}
	if sameDirectory(project, tree.Path) {
		result.Protection = contracts.WorktreePrimary
		return result, nil
	}
	if tree.BaseRef == "" {
		result.Protection = contracts.WorktreeExternal
		return result, nil
	}
	if result.Dirty {
		result.Protection = contracts.WorktreeDirty
		return result, nil
	}
	branch, err := Output(ctx, tree.Path, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || branch != "refs/heads/"+tree.Branch {
		return result, errors.New("the worktree branch has changed")
	}
	source, err := Output(ctx, project, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || !sameDirectory(source, common) {
		return result, errors.New("the worktree belongs to a different repository")
	}
	if !sameDirectory(filepath.Dir(admin), filepath.Join(common, "worktrees")) {
		return result, errors.New("worktree registration is invalid")
	}
	for _, name := range []string{"locked", "index.lock", "HEAD.lock", "MERGE_HEAD", "REVERT_HEAD", "CHERRY_PICK_HEAD", "BISECT_START", "rebase-merge", "rebase-apply", "sequencer"} {
		if _, err = os.Lstat(filepath.Join(admin, name)); !errors.Is(err, os.ErrNotExist) {
			result.Protection = contracts.WorktreeLocked
			return result, nil
		}
	}
	if tree.BaseRef == tree.Branch {
		return result, errors.New("invalid worktree base branch")
	}
	if _, err = Output(ctx, project, "merge-base", "--is-ancestor", result.Head, "refs/heads/"+tree.BaseRef); err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		result.Protection = contracts.WorktreeUnmerged
		return result, nil
	}
	result.Protection = ""
	return result, nil
}

func RemoveClean(ctx context.Context, project, path, branch, head string) error {
	current, err := Output(ctx, path, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || current != "refs/heads/"+branch || branch == "" {
		return errors.New("the worktree branch changed")
	}
	now, err := Output(ctx, path, "rev-parse", "--verify", "HEAD")
	if err != nil || now != head || head == "" {
		return errors.New("the worktree revision changed")
	}
	status := contracts.WorktreeStatus{Worktree: contracts.Worktree{Path: path}}
	if err = readChanges(ctx, &status, true); err != nil {
		return err
	}
	if status.Dirty {
		return errors.New("the worktree contains changes or ignored files")
	}
	_, err = Output(ctx, project, "worktree", "remove", "--", path)
	return err
}
