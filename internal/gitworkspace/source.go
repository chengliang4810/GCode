package gitworkspace

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const SourceTimeout = 3 * time.Second

// Observe only execution provenance, without loading the ref/worktree picker.
// Git's documented exit-1 states are valid for detached/unborn HEAD; other
// failures must not clear good metadata and advance its observation time.
func InspectSource(ctx context.Context, directory string) (*Repository, error) {
	branch, err := Output(ctx, directory, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil && !gitSourceExitOne(err) {
		return nil, err
	}
	root, head, headErr := revParseWithHead(ctx, directory, "rev-parse", "--show-toplevel")
	if headErr != nil {
		if branch == "" || !gitSourceExitOne(headErr) {
			return nil, headErr
		}
		// A missing branch ref is a real unborn branch, not a failed HEAD probe
		// in an otherwise committed checkout.
		if _, err := Output(ctx, directory, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); !gitSourceExitOne(err) {
			return nil, headErr
		}
		root, err = Output(ctx, directory, "rev-parse", "--show-toplevel")
		if err != nil {
			return nil, err
		}
	}
	return &Repository{Root: filepath.Clean(root), Branch: branch, Head: head}, nil
}

func revParseWithHead(ctx context.Context, directory string, args ...string) (string, string, error) {
	data, err := Output(ctx, directory, append(args, "--verify", "--quiet", "HEAD")...)
	if err != nil {
		return "", "", err
	}
	// Git paths may contain newlines. Only the last line is the verified HEAD.
	end := strings.LastIndexByte(data, '\n')
	if end <= 0 {
		return "", "", errors.New("missing Git path or HEAD")
	}
	return data[:end], data[end+1:], nil
}

func gitSourceExitOne(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}
