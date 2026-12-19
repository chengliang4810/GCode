package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
)

func (e *Engine) treeInUseLocked(tree contracts.Worktree) bool {
	if gitworkspace.HasSession(e.state.Sessions, tree) {
		return true
	}
	for _, terminal := range e.state.Terminals {
		if e.terminals[terminal.ID] != nil && gitworkspace.Contains(tree, terminal.CWD) {
			return true
		}
	}
	for _, project := range e.state.Projects {
		if gitworkspace.Contains(tree, project.Path) {
			return true
		}
	}
	return false
}

func (e *Engine) liveCheckoutPathsLocked() map[string]struct{} {
	paths := make(map[string]struct{})
	for _, s := range e.state.Sessions {
		paths[s.CWD] = struct{}{}
	}
	for _, terminal := range e.state.Terminals {
		if e.terminals[terminal.ID] != nil {
			paths[terminal.CWD] = struct{}{}
		}
	}
	for _, project := range e.state.Projects {
		paths[project.Path] = struct{}{}
	}
	delete(paths, "")
	return paths
}

func (e *Engine) releaseWorktreeLocked(session contracts.Session, now time.Time) bool {
	changed := false
	for i := range e.state.Projects {
		project := &e.state.Projects[i]
		for j, tree := range project.Worktrees {
			if tree.StorageRootID == "" || !gitworkspace.UsesTree(tree, session) || gitworkspace.HasSession(e.state.Sessions, tree) || tree.ReleasedAt.Equal(now) {
				continue
			}
			project.Worktrees[j].ReleasedAt = now
			changed = true
		}
	}
	return changed
}

func (e *Engine) worktreeProjectLocked(ctx context.Context, projectID string) (contracts.Project, error) {
	if err := e.checkLocked(ctx); err != nil {
		return contracts.Project{}, err
	}
	for _, project := range e.state.Projects {
		if projectID != "" && project.ID == projectID {
			project.Worktrees = slices.Clone(project.Worktrees)
			return project, nil
		}
	}
	return contracts.Project{}, errors.New("project not found")
}

func (e *Engine) ListWorktrees(ctx context.Context, request contracts.WorktreeListRequest) ([]contracts.WorktreeStatus, error) {
	e.mu.Lock()
	project, err := e.worktreeProjectLocked(ctx, request.ProjectID)
	if err != nil {
		e.mu.Unlock()
		return nil, err
	}
	job, finish, err := e.git.Begin(ctx, project.ID, gitworkspace.Read, "")
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	defer finish()
	repo, err := gitworkspace.Inspect(job, project.Path)
	if err != nil {
		return nil, err
	}
	gitworkspace.RestoreManagedTrees(repo.Trees, project.Worktrees)
	rows := make([]contracts.WorktreeStatus, 0, len(repo.Trees))
	for i, tree := range repo.Trees {
		row, err := gitworkspace.State(job, project.Path, tree)
		if job.Err() != nil {
			return nil, job.Err()
		}
		switch {
		case i == 0 || gitworkspace.SamePath(tree.Path, repo.Root):
			row.Protection = contracts.WorktreePrimary
		case err != nil:
			row.Protection = contracts.WorktreeUnavailable
		case tree.StorageRootID == "":
			row.Protection = contracts.WorktreeExternal
		case gitworkspace.ValidateManaged(e.storage, tree, repo.Root) != nil:
			row.Protection = contracts.WorktreeUnavailable
		}
		rows = append(rows, row)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	latest, err := e.worktreeProjectLocked(ctx, project.ID)
	if err != nil || !gitworkspace.SameRecordedPath(latest.Path, project.Path) {
		return nil, errors.New("the selected project changed")
	}
	for i := range rows {
		row := &rows[i]
		for _, s := range e.state.Sessions {
			if gitworkspace.UsesTree(row.Worktree, s) {
				row.Sessions = append(row.Sessions, contracts.WorktreeSession{ID: s.ID, Title: s.Title})
			}
		}
		if row.Protection == "" && e.treeInUseLocked(row.Worktree) {
			row.Protection = contracts.WorktreeInUse
		}
	}
	return rows, nil
}

func (e *Engine) CreateWorktree(ctx context.Context, request contracts.WorktreeCreateRequest) (contracts.Worktree, error) {
	var created contracts.Worktree
	e.mu.Lock()
	project, err := e.worktreeProjectLocked(ctx, request.ProjectID)
	if err != nil {
		e.mu.Unlock()
		return created, err
	}
	settings := e.state.Settings.General
	rootID := e.storage.ActiveRootID()
	job, finish, err := e.gitMutationLocked(ctx, project.ID)
	e.mu.Unlock()
	if err != nil {
		return created, err
	}
	defer finish()
	root, err := e.storage.Resolve(rootID)
	if err != nil {
		return created, err
	}
	plan := contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: request.Base}
	checkout, err := gitworkspace.PrepareCheckout(job, settings, project, plan, root)
	if err != nil {
		return created, errors.Join(err, gitworkspace.Cleanup(checkout))
	}
	checkout.SetStorageRoot(rootID)
	for _, tree := range checkout.Repo.Trees {
		if tree.ID == checkout.WorktreeID {
			created = tree
			break
		}
	}
	if created.ID == "" {
		return created, errors.Join(errors.New("new worktree is unavailable"), gitworkspace.Cleanup(checkout))
	}
	e.mu.Lock()
	current, err := e.worktreeProjectLocked(job, project.ID)
	if err == nil && !gitworkspace.SameRecordedPath(current.Path, project.Path) {
		err = errors.New("project changed while creating a worktree")
	}
	if err == nil {
		projects := slices.Clone(e.state.Projects)
		refs := maps.Clone(e.state.RepoRefs)
		for key, row := range refs {
			row.Rows = slices.Clone(row.Rows)
			refs[key] = row
		}
		checkout.Repo.Apply(&e.state, project.ID)
		if err = e.persistLocked(); err != nil {
			e.state.Projects, e.state.RepoRefs = projects, refs
		} else {
			checkout.Accepted = true
			e.startProjectFilesLocked(current)
			e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged})
		}
	}
	e.mu.Unlock()
	if err != nil {
		return contracts.Worktree{}, errors.Join(err, gitworkspace.Cleanup(checkout))
	}
	return created, nil
}

func (e *Engine) RemoveWorktree(ctx context.Context, request contracts.WorktreeRemoveRequest) error {
	if request.Head == "" {
		return errors.New("refresh worktrees before removing")
	}
	return e.removeWorktree(ctx, request, time.Time{}, time.Time{})
}

func (e *Engine) removeWorktree(ctx context.Context, request contracts.WorktreeRemoveRequest, released, now time.Time) error {
	e.mu.Lock()
	project, err := e.worktreeProjectLocked(ctx, request.ProjectID)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	job, finish, err := e.gitMutationLocked(ctx, project.ID)
	e.mu.Unlock()
	if err != nil {
		return err
	}
	defer finish()
	repo, err := gitworkspace.Inspect(job, project.Path)
	if err != nil {
		return err
	}
	gitworkspace.RestoreManagedTrees(repo.Trees, project.Worktrees)
	index := slices.IndexFunc(repo.Trees, func(tree contracts.Worktree) bool { return tree.ID == request.WorktreeID })
	if index <= 0 || gitworkspace.SamePath(repo.Trees[index].Path, repo.Root) {
		return errors.New("only a linked worktree can be removed")
	}
	tree := repo.Trees[index]
	if err := gitworkspace.ValidateManaged(e.storage, tree, repo.Root); err != nil {
		return err
	}
	row, err := gitworkspace.State(job, project.Path, tree)
	if err != nil {
		return err
	}
	if row.Protection != "" {
		if !released.IsZero() {
			return nil
		}
		return fmt.Errorf("worktree retained: %s", row.Protection)
	}
	if request.Head != "" && row.Head != request.Head {
		return errors.New("the worktree changed, refresh before removing")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	current, err := e.worktreeProjectLocked(job, project.ID)
	if err != nil {
		return err
	}
	if !gitworkspace.SameRecordedPath(current.Path, project.Path) || !slices.Contains(current.Worktrees, tree) || e.treeInUseLocked(tree) {
		return errors.New("the worktree is in use or changed")
	}
	if !released.IsZero() && (!tree.ReleasedAt.Equal(released) || !retentionDue(now, released, e.state.Settings.General.WorktreeCleanupAfter)) {
		return errors.New("worktree retention changed")
	}
	paths := e.liveCheckoutPathsLocked()
	if err := e.withStateUnlocked(true, func() error {
		if err := gitworkspace.ValidateManaged(e.storage, tree, repo.Root); err != nil {
			return err
		}
		canonical := tree
		canonical.Path = gitworkspace.CanonicalPath(tree.Path)
		for path := range paths {
			if gitworkspace.Contains(canonical, gitworkspace.CanonicalPath(path)) {
				return errors.New("the worktree is in use")
			}
		}
		return gitworkspace.RemoveClean(job, project.Path, tree.Path, tree.Branch, row.Head)
	}); err != nil {
		return err
	}
	repo.Trees = slices.Delete(repo.Trees, index, index+1)
	for i := range repo.Refs {
		if gitworkspace.SameRecordedPath(repo.Refs[i].WorktreePath, tree.Path) {
			repo.Refs[i].WorktreePath = ""
		}
	}
	repo.Apply(&e.state, project.ID)
	err = e.persistLocked()
	e.startProjectFilesLocked(current)
	e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged})
	return err
}

func retentionDue(now, since time.Time, after string) bool {
	days := contracts.RetentionDays(after)
	return days > 0 && !since.IsZero() && !since.Add(time.Duration(days)*24*time.Hour).After(now)
}
