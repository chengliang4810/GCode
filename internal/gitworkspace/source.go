package gitworkspace

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"time"
)

const SourceTimeout = 3 * time.Second

// Observe only execution provenance, without loading the ref/worktree picker.
// Git's documented exit-1 states are valid for detached/unborn HEAD; other
// failures must not clear good metadata and advance its observation time.
func InspectSource(ctx context.Context, directory string) (*Repository, error) {
	root, err := Output(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	branch, err := Output(ctx, directory, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil && !gitSourceExitOne(err) {
		return nil, err
	}
	head, headErr := Output(ctx, directory, "rev-parse", "--verify", "--quiet", "HEAD")
	if headErr != nil {
		if branch == "" || !gitSourceExitOne(headErr) {
			return nil, headErr
		}
		// A missing branch ref is a real unborn branch, not a failed HEAD probe
		// in an otherwise committed checkout.
		if _, err := Output(ctx, directory, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); !gitSourceExitOne(err) {
			return nil, headErr
		}
	}
	return &Repository{Root: filepath.Clean(root), Branch: branch, Head: head}, nil
}

func gitSourceExitOne(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}
