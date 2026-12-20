package engine

import (
	"context"
	"errors"
	"maps"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
)

func (e *Engine) worktreesLocked() gitworkspace.Worktrees {
	w := gitworkspace.Worktrees{Projects: e.state.Projects, Sessions: e.state.Sessions, Retention: e.state.Settings.General.WorktreeCleanupAfter}
	for _, terminal := range e.state.Terminals {
		if e.terminals[terminal.ID] != nil {
			w.TerminalPaths = append(w.TerminalPaths, terminal.CWD)
		}
	}
	return w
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
	rows, err := gitworkspace.ListWorktrees(job, e.storage, project)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	latest, err := e.worktreeProjectLocked(ctx, project.ID)
	if err != nil || !gitworkspace.SameRecordedPath(latest.Path, project.Path) {
		return nil, errors.New("the selected project changed")
	}
	e.worktreesLocked().AddUsage(rows)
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
	return e.removeWorktree(ctx, gitworkspace.Removal{Request: request})
}

func (e *Engine) removeWorktree(ctx context.Context, candidate gitworkspace.Removal) error {
	request := candidate.Request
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
	check, err := candidate.Inspect(job, e.storage, project)
	if err != nil || check == nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	current, err := e.worktreeProjectLocked(job, project.ID)
	if err != nil {
		return err
	}
	paths, err := check.Verify(current, e.worktreesLocked())
	if err != nil {
		return err
	}
	var repo *gitworkspace.Repository
	if err := e.withStateUnlocked(true, func() error {
		var err error
		repo, err = check.Remove(job, e.storage, paths)
		return err
	}); err != nil {
		return err
	}
	repo.Apply(&e.state, project.ID)
	err = e.persistLocked()
	e.startProjectFilesLocked(current)
	e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged})
	return err
}
