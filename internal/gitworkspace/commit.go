package gitworkspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gcode/internal/contracts"
)

type frozenCommit struct {
	binding    WorktreeBinding
	tree, head string
}

func Status(ctx context.Context, directory string) (contracts.GitStatus, error) {
	var status contracts.GitStatus
	err := withCommitIndex(ctx, directory, false, func(index commitIndex) error {
		var err error
		status, _, err = index.freeze(ctx, true)
		if err != nil && ctx.Err() == nil && len(status.Staged) > 0 && status.IncludeAllError != "" {
			// The staged selection is complete even when Git cannot add the
			// working files. Only the staged revision is valid in this case.
			return nil
		}
		return err
	})
	return status, err
}

func (index commitIndex) freeze(ctx context.Context, includeAll bool) (contracts.GitStatus, frozenCommit, error) {
	var result contracts.GitStatus
	source, err := InspectSource(ctx, index.root)
	if err != nil {
		return result, frozenCommit{}, err
	}
	if source.Branch == "" {
		return result, frozenCommit{}, errors.New("select a branch before committing")
	}
	if source.worktreeID == "" {
		return result, frozenCommit{}, ErrWorktreeChanged
	}
	result.Branch = source.Branch
	// A staged-only operation must not run clean filters on working files.
	paths, err := index.git(ctx, "", "diff", "--cached", "--name-only", "--no-renames", "--no-ext-diff",
		"--no-textconv", "--ita-invisible-in-index", "-z", "--ignore-submodules=none", "--")
	if err != nil {
		return result, frozenCommit{}, err
	}
	for path := range strings.SplitSeq(paths, "\x00") {
		if path == "" {
			continue
		}
		if !utf8.ValidString(path) || !filepath.IsLocal(path) {
			return result, frozenCommit{}, errors.New("invalid Git index path")
		}
		result.Staged = append(result.Staged, path)
	}
	tree, err := index.git(ctx, "", "write-tree")
	if err != nil {
		return result, frozenCommit{}, fmt.Errorf("cannot freeze the staged tree: %w", err)
	}
	digest := sha256.New()
	fmt.Fprintf(digest, "%s\x00%s\x00%s\x00%s\x00%s", source.Root, source.worktreeID, source.Branch, source.Head, tree)
	result.Revision = fmt.Sprintf("%x", digest.Sum(nil))
	if includeAll {
		tree, err = index.freezeAll(ctx, &result, tree)
		if err != nil {
			err = fmt.Errorf("cannot include all working files: %w", err)
			result.IncludeAllError = err.Error()
			return result, frozenCommit{}, err
		}
		result.Revision += "." + tree
	}
	return result, frozenCommit{binding: WorktreeBinding{Root: source.Root, ID: source.worktreeID}, tree: tree, head: source.Head}, nil
}

func (index commitIndex) freezeAll(ctx context.Context, result *contracts.GitStatus, staged string) (string, error) {
	state, err := index.git(ctx, "", "status", "--porcelain=v1", "--no-renames", "-z", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return "", err
	}
	for entry := range strings.SplitSeq(state, "\x00") {
		if entry == "" {
			continue
		}
		if len(entry) < 4 || entry[2] != ' ' || !utf8.ValidString(entry) || !filepath.IsLocal(entry[3:]) {
			return "", errors.New("invalid Git status entry")
		}
		if entry[1] != ' ' {
			result.Unstaged = append(result.Unstaged, entry[3:])
		}
	}
	if len(result.Unstaged) == 0 {
		return staged, nil
	}
	paths := strings.Join(result.Unstaged, "\x00") + "\x00"
	if _, err := index.git(ctx, paths, "--literal-pathspecs", "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
		return "", err
	}
	return index.git(ctx, "", "write-tree")
}

func Commit(ctx context.Context, directory string, request contracts.GitCommitRequest) (contracts.GitCommitResult, error) {
	var result contracts.GitCommitResult
	message := strings.TrimSpace(request.Message)
	if message == "" || len(message) > 65536 || strings.ContainsRune(message, 0) {
		return result, errors.New("invalid commit message")
	}
	err := withCommitIndex(ctx, directory, true, func(index commitIndex) error {
		if err := index.checkOperation(); err != nil {
			return err
		}
		status, frozen, err := index.freeze(ctx, request.IncludeAll)
		if err != nil {
			return err
		}
		revision := request.Revision
		if !request.IncludeAll {
			revision, _, _ = strings.Cut(revision, ".")
		}
		if status.Revision != revision {
			return errors.New("the checkout changed, refresh before committing")
		}
		if len(status.Staged) == 0 && (!request.IncludeAll || len(status.Unstaged) == 0) {
			return errors.New("no changes selected for commit")
		}
		if err := index.publishObjects(ctx, frozen); err != nil {
			return err
		}
		sha, err := index.createCommit(ctx, frozen, message)
		if err != nil {
			return err
		}
		if err := index.publishCommit(ctx, frozen, status.Branch, sha, message); err != nil {
			return err
		}
		result.SHA = sha
		if request.IncludeAll {
			if err := os.Rename(index.path, index.original); err != nil {
				return fmt.Errorf("%w at %q: %w", errInstallIndex, index.path, err)
			}
		}
		// A post-commit hook cannot veto a published commit.
		index.path = index.original
		_ = index.hook(ctx, "post-commit")
		return nil
	})
	return result, err
}
