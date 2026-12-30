package gitworkspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	binding := SessionBinding(session)
	if !LinkedWorkspace(session, project) {
		if binding.ID != "" {
			return session, binding.Verify(ctx, session.CWD)
		}
		if project.ID == "" || !SameRecordedPath(project.Path, session.CWD) ||
			(!project.GitDetected && project.FilesState != contracts.LoadLoading) {
			return session, nil
		}
		return bindProject(ctx, session, project)
	}
	removed, err := WorkspaceRemoved(ctx, session, project)
	if err != nil {
		return session, err
	}
	if !removed {
		probe, cancel := context.WithTimeout(ctx, SourceTimeout)
		defer cancel()
		repo, err := InspectSource(probe, session.CWD)
		if err != nil {
			return session, fmt.Errorf("verify session worktree: %w", err)
		}
		if !SamePath(repo.Root, session.CWD) {
			return session, errors.New("session worktree was replaced by a different directory")
		}
		if repo.worktreeID != binding.ID {
			return session, ErrWorktreeChanged
		}
		if err := verifyRepository(probe, project.Path, session.CWD); err != nil {
			return session, err
		}
		if err := binding.Check(); err != nil {
			return session, err
		}
		session.Branch, session.SourceContext = repo.Branch, repo.Source(session.CWD)
		session.WorktreeMissing = false
		return session, nil
	}
	if !allowMove {
		return session, errors.New("session worktree has been removed")
	}
	return bindProject(ctx, session, project)
}

// A missing executable cannot confirm that a project is outside Git.
// Only an unbound directory without checkout metadata may run without it.
func allowPlainProject(project contracts.Project, err error) bool {
	if project.GitDetected || ProjectBinding(project).ID != "" {
		return false
	}
	if errors.Is(err, ErrNotRepository) {
		return true
	}
	if !errors.Is(err, exec.ErrNotFound) || !filepath.IsAbs(project.Path) {
		return false
	}
	dir, err := filepath.EvalSymlinks(project.Path)
	if err != nil {
		return false
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return false
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, os.ErrNotExist) {
			return false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return true
		}
		dir = parent
	}
}

func bindProject(ctx context.Context, session contracts.Session, project contracts.Project) (contracts.Session, error) {
	probe, cancel := context.WithTimeout(ctx, SourceTimeout)
	defer cancel()
	repo, err := InspectSource(probe, project.Path)
	if err != nil && session.WorktreeID == "" && allowPlainProject(project, err) {
		return session, nil
	}
	if err != nil {
		return session, fmt.Errorf("project workspace unavailable: %w", err)
	}
	if binding := ProjectBinding(project); binding.ID != "" && binding.ID != repo.worktreeID {
		return session, ErrWorktreeChanged
	}
	next := session
	next.CWD, next.Branch, next.WorktreeID = project.Path, repo.Branch, ""
	next.WorktreeMissing = false
	next.SourceContext = repo.Source(next.CWD)
	return next, nil
}

func verifyRepository(ctx context.Context, project, directory string) error {
	common, err := Output(ctx, directory, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	projectCommon, err := Output(ctx, project, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	if !sameDirectory(common, projectCommon) {
		return ErrWorktreeChanged
	}
	return nil
}
