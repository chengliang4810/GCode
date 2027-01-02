package gitworkspace

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gcode/internal/contracts"
)

const SourceTimeout = 3 * time.Second

var ErrWorktreeChanged = errors.New("the worktree registration changed")

func (repo *Repository) Source(cwd string) *contracts.ConversationSourceContext {
	return &contracts.ConversationSourceContext{
		CheckoutID: repo.worktreeID, RepoRoot: repo.Root, CWD: cwd,
		Branch: repo.Branch, HeadSHA: repo.Head, ObservedAt: time.Now(),
	}
}

func InspectSource(ctx context.Context, directory string) (*Repository, error) {
	return inspect(ctx, directory, false)
}

func inspect(ctx context.Context, directory string, withRefs bool) (*Repository, error) {
	binding, err := ResolveWorktree(ctx, directory)
	if err != nil {
		return nil, err
	}
	// A concurrent switch can split symbolic-ref and rev-parse. Accept only
	// a pair confirmed together by Git's worktree record. Retry one torn read.
	for range 2 {
		repo := &Repository{Root: binding.Root, worktreeID: binding.ID}
		if err := repo.readHead(ctx, directory); err != nil {
			return nil, err
		}
		if withRefs {
			if err := repo.readRefs(ctx, directory); err != nil {
				return nil, err
			}
		}
		matched, err := repo.readWorktrees(ctx, directory, withRefs)
		if err != nil {
			return nil, err
		}
		if err := binding.Verify(ctx, directory); err != nil {
			return nil, err
		}
		if matched {
			return repo, nil
		}
	}
	return nil, errors.New("the Git HEAD reference changed during inspection")
}

func (repo *Repository) readHead(ctx context.Context, directory string) error {
	branch, err := Output(ctx, directory, "symbolic-ref", "--quiet", "HEAD")
	if err != nil && !gitSourceExitOne(err) {
		return err
	}
	branch = strings.TrimPrefix(branch, "refs/heads/")
	head, headErr := Output(ctx, directory, "rev-parse", "--verify", "--quiet", "HEAD")
	if headErr != nil {
		if branch == "" || !gitSourceExitOne(headErr) {
			return headErr
		}
		// A missing branch ref is a real unborn branch, not a failed HEAD probe
		// in an otherwise committed checkout.
		if _, err := Output(ctx, directory, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); !gitSourceExitOne(err) {
			return headErr
		}
	}
	repo.Branch, repo.Head = branch, head
	return nil
}

func (repo *Repository) readWorktrees(ctx context.Context, directory string, withRefs bool) (bool, error) {
	data, err := Output(ctx, directory, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return false, err
	}
	var found, matched, primaryMatches bool
	firstRecord := true
	for record := range strings.SplitSeq(data, "\x00\x00") {
		first, rest, _ := strings.Cut(record, "\x00")
		path, ok := strings.CutPrefix(first, "worktree ")
		if !ok {
			continue
		}
		path = filepath.Clean(path)
		var branch, head string
		for field := range strings.SplitSeq(rest, "\x00") {
			if value, ok := strings.CutPrefix(field, "branch refs/heads/"); ok {
				branch = value
			}
			if value, ok := strings.CutPrefix(field, "HEAD "); ok && strings.Trim(value, "0") != "" {
				head = value
			}
		}
		consistent := repo.Branch == branch && repo.Head == head
		if firstRecord {
			primaryMatches, firstRecord = consistent, false
		}
		if SameRecordedPath(path, repo.Root) || SamePath(path, repo.Root) {
			found, matched = true, consistent
			if !withRefs {
				return matched, nil
			}
		}
		if withRefs {
			repo.Trees = append(repo.Trees, contracts.Worktree{ID: WorktreeID(path), Path: path, Name: filepath.Base(path), Branch: branch})
		}
	}
	if found {
		return matched, nil
	}
	// With --separate-git-dir Git can print the metadata directory for
	// the first row. Only the primary checkout owns the common Git dir.
	dirs, err := Output(ctx, directory, "rev-parse", "--path-format=absolute", "--absolute-git-dir", "--git-common-dir")
	if err != nil {
		return false, err
	}
	admin, common, ok := strings.Cut(dirs, "\n")
	if firstRecord || !ok || !sameDirectory(admin, common) {
		return false, ErrWorktreeChanged
	}
	if withRefs {
		tree := &repo.Trees[0]
		tree.Path, tree.Name, tree.ID = repo.Root, filepath.Base(repo.Root), repo.worktreeID
	}
	return primaryMatches, nil
}

func gitSourceExitOne(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}
