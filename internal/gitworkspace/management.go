package gitworkspace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

type Worktrees struct {
	Projects      []contracts.Project
	Sessions      []contracts.Session
	TerminalPaths []string
	Retention     string
}

func (w Worktrees) inUse(tree contracts.Worktree) bool {
	return HasSession(w.Sessions, tree) || w.pathInUse(tree)
}

func (w Worktrees) pathInUse(tree contracts.Worktree) bool {
	for _, path := range w.TerminalPaths {
		if Contains(tree, path) {
			return true
		}
	}
	for _, project := range w.Projects {
		if Contains(tree, project.Path) {
			return true
		}
	}
	return false
}

func (w Worktrees) livePaths() map[string]struct{} {
	paths := make(map[string]struct{}, len(w.TerminalPaths)+len(w.Projects))
	for _, s := range w.Sessions {
		paths[s.CWD] = struct{}{}
	}
	for _, path := range w.TerminalPaths {
		paths[path] = struct{}{}
	}
	for _, p := range w.Projects {
		paths[p.Path] = struct{}{}
	}
	delete(paths, "")
	return paths
}

func (w Worktrees) Release(previous []contracts.Session, now time.Time) bool {
	changed := false
	for _, project := range w.Projects {
		for i, tree := range project.Worktrees {
			if tree.StorageRootID == "" || tree.ReleasedAt.Equal(now) || !HasSession(previous, tree) || HasSession(w.Sessions, tree) {
				continue
			}
			project.Worktrees[i].ReleasedAt = now
			changed = true
		}
	}
	return changed
}

type Removal struct {
	Request  contracts.WorktreeRemoveRequest
	released time.Time
	at       time.Time
}

func (w Worktrees) Expired(now time.Time) []Removal {
	if w.Retention == "" {
		return nil
	}
	var expired []Removal
	for _, project := range w.Projects {
		for _, tree := range project.Worktrees {
			if tree.StorageRootID == "" || !contracts.RetentionDue(now, tree.ReleasedAt, w.Retention) || w.inUse(tree) {
				continue
			}
			expired = append(expired, Removal{Request: contracts.WorktreeRemoveRequest{ProjectID: project.ID, WorktreeID: tree.ID}, released: tree.ReleasedAt, at: now})
		}
	}
	return expired
}

func ListWorktrees(ctx context.Context, roots *storage.Store, project contracts.Project) ([]contracts.WorktreeStatus, error) {
	repo, err := Inspect(ctx, project.Path)
	if err != nil {
		return nil, err
	}
	RestoreManagedTrees(repo.Trees, project.Worktrees)
	rows := make([]contracts.WorktreeStatus, 0, len(repo.Trees))
	for i, tree := range repo.Trees {
		row, err := State(ctx, project.Path, tree)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		switch {
		case i == 0 || SamePath(tree.Path, repo.Root):
			row.Protection = contracts.WorktreePrimary
		case err != nil:
			row.Protection = contracts.WorktreeUnavailable
		case tree.StorageRootID == "":
			row.Protection = contracts.WorktreeExternal
		case ValidateManaged(roots, tree, repo.Root) != nil:
			row.Protection = contracts.WorktreeUnavailable
		}
		rows = append(rows, row)
	}

	return rows, nil
}

func (w Worktrees) AddUsage(rows []contracts.WorktreeStatus) {
	for i := range rows {
		row := &rows[i]
		for _, s := range w.Sessions {
			if UsesTree(row.Worktree, s) {
				row.Sessions = append(row.Sessions, contracts.WorktreeSession{ID: s.ID, Title: s.Title})
			}
		}
		if row.Protection == "" && (len(row.Sessions) > 0 || w.pathInUse(row.Worktree)) {
			row.Protection = contracts.WorktreeInUse
		}
	}
}

type CheckedRemoval struct {
	removal Removal
	repo    *Repository
	index   int
	head    string
	path    string
}

func (r Removal) Inspect(ctx context.Context, roots *storage.Store, project contracts.Project) (*CheckedRemoval, error) {
	request := r.Request
	if request.ProjectID != project.ID || request.WorktreeID == "" {
		return nil, errors.New("choose a worktree in this project")
	}
	if r.released.IsZero() && request.Head == "" {
		return nil, errors.New("refresh worktrees before removing")
	}
	repo, err := Inspect(ctx, project.Path)
	if err != nil {
		return nil, err
	}
	RestoreManagedTrees(repo.Trees, project.Worktrees)
	index := slices.IndexFunc(repo.Trees, func(tree contracts.Worktree) bool { return tree.ID == request.WorktreeID })
	if index <= 0 || SamePath(repo.Trees[index].Path, repo.Root) {
		return nil, errors.New("only a linked worktree can be removed")
	}
	tree := repo.Trees[index]
	if err := ValidateManaged(roots, tree, repo.Root); err != nil {
		return nil, err
	}
	row, err := State(ctx, project.Path, tree)
	if err != nil {
		return nil, err
	}
	if row.Protection != "" {
		if !r.released.IsZero() {
			return nil, nil
		}
		return nil, fmt.Errorf("worktree retained: %s", row.Protection)
	}
	if request.Head != "" && row.Head != request.Head {
		return nil, errors.New("the worktree changed, refresh before removing")
	}

	return &CheckedRemoval{removal: r, repo: repo, index: index, head: row.Head, path: project.Path}, nil
}

func (r *CheckedRemoval) Verify(current contracts.Project, w Worktrees) (map[string]struct{}, error) {
	tree := r.repo.Trees[r.index]
	if current.ID != r.removal.Request.ProjectID || !SameRecordedPath(current.Path, r.path) || !slices.Contains(current.Worktrees, tree) || w.inUse(tree) {
		return nil, errors.New("the worktree is in use or changed")
	}
	released := r.removal.released
	if !released.IsZero() && (!tree.ReleasedAt.Equal(released) || !contracts.RetentionDue(r.removal.at, released, w.Retention)) {
		return nil, errors.New("worktree retention changed")
	}
	return w.livePaths(), nil
}

func (r *CheckedRemoval) Remove(ctx context.Context, roots *storage.Store, paths map[string]struct{}) (*Repository, error) {
	repo := r.repo
	tree := repo.Trees[r.index]
	if err := ValidateManaged(roots, tree, repo.Root); err != nil {
		return nil, err
	}
	canonical := tree
	canonical.Path = CanonicalPath(tree.Path)
	for path := range paths {
		if Contains(canonical, CanonicalPath(path)) {
			return nil, errors.New("the worktree is in use")
		}
	}
	if err := RemoveClean(ctx, r.path, tree.Path, tree.Branch, r.head); err != nil {
		return nil, err
	}
	repo.Trees = slices.Delete(repo.Trees, r.index, r.index+1)
	for i := range repo.Refs {
		if SameRecordedPath(repo.Refs[i].WorktreePath, tree.Path) {
			repo.Refs[i].WorktreePath = ""
		}
	}
	return repo, nil
}
