package gitworkspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
)

func LinkedWorkspace(session contracts.Session, project contracts.Project) bool {
	return session.WorktreeID != "" && project.ID != "" && session.CWD != "" &&
		!SameRecordedPath(session.CWD, project.Path)
}

// A leftover folder is not a checkout. Treat it as removed only when Git
// confirms both its worktree registration and recorded branch are gone.
func WorkspaceRemoved(ctx context.Context, session contracts.Session, project contracts.Project) (bool, error) {
	info, err := os.Stat(session.CWD)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("session worktree: %w", err)
	}
	if !info.IsDir() {
		return false, errors.New("session worktree path is no longer a directory")
	}
	if !LinkedWorkspace(session, project) {
		return false, nil
	}
	if _, err := os.Lstat(filepath.Join(session.CWD, ".git")); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("session worktree metadata: %w", err)
	}
	probe, cancel := context.WithTimeout(ctx, SourceTimeout)
	defer cancel()
	trees, err := Output(probe, project.Path, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return false, err
	}
	for _, field := range strings.Split(trees, "\x00") {
		if path, ok := strings.CutPrefix(field, "worktree "); ok && SamePath(path, session.CWD) {
			return false, nil
		}
	}
	if session.Branch == "" {
		return false, nil
	}
	_, err = Output(probe, project.Path, "show-ref", "--verify", "--quiet", "refs/heads/"+session.Branch)
	if gitSourceExitOne(err) {
		return true, nil
	}
	return false, err
}

// Prepare outside the state view lock before loading instructions, hooks or tools.
// A missing linked checkout may move only at a new task boundary. Other failures
// and replaced directories must never silently choose a different workspace.
func PrepareWorkspace(ctx context.Context, session contracts.Session, project contracts.Project,
	allowMove bool,
) (contracts.Session, error) {
	if !LinkedWorkspace(session, project) {
		return session, nil
	}
	removed, err := WorkspaceRemoved(ctx, session, project)
	if err != nil {
		return session, err
	}
	if !removed {
		probe, cancel := context.WithTimeout(ctx, SourceTimeout)
		defer cancel()
		common, err := worktreeCommonDir(probe, session.CWD)
		if err != nil {
			return session, fmt.Errorf("verify session worktree: %w", err)
		}
		projectCommon, err := Output(probe, project.Path, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return session, err
		}
		if !SamePath(common, projectCommon) {
			return session, errors.New("session worktree now belongs to a different repository")
		}
		return session, nil
	}
	if !allowMove {
		return session, errors.New("session worktree has been removed")
	}
	probe, cancel := context.WithTimeout(ctx, SourceTimeout)
	defer cancel()
	repo, err := InspectSource(probe, project.Path)
	if err != nil {
		return session, fmt.Errorf("project workspace unavailable: %w", err)
	}
	next := session
	next.CWD, next.Branch, next.WorktreeID = project.Path, repo.Branch, ""
	next.WorktreeMissing = false
	next.SourceContext = Source(repo, next.CWD, next.WorktreeID)
	return next, nil
}

func worktreeCommonDir(ctx context.Context, dir string) (string, error) {
	args := []string{"rev-parse", "--is-inside-work-tree", "--show-cdup", "--path-format=absolute", "--git-common-dir"}
	info, err := Output(ctx, dir, append(args, "--verify", "--quiet", "HEAD")...)
	if gitSourceExitOne(err) {
		// A new branch can have no commit. InspectSource distinguishes that
		// state from a corrupt ref before accepting the directory.
		if _, err := InspectSource(ctx, dir); err != nil {
			return "", err
		}
		info, err = Output(ctx, dir, args...)
	} else if err == nil {
		// Only the final line is the verified HEAD. Paths may contain newlines.
		if end := strings.LastIndexByte(info, '\n'); end >= 0 {
			info = info[:end]
		}
	}
	if err != nil {
		return "", err
	}
	// --show-cdup prints an empty line only at the worktree root.
	common, root := strings.CutPrefix(info, "true\n\n")
	if !root || common == "" {
		return "", errors.New("session worktree was replaced by a different directory")
	}
	return common, nil
}
