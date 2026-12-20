package engine

import (
	"context"
	"errors"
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
	plan := contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: request.Base}
	e.mu.Lock()
	task, err := e.checkoutRequestLocked(ctx, request.ProjectID, "", plan)
	e.mu.Unlock()
	if err != nil {
		return contracts.Worktree{}, err
	}
	var created contracts.Worktree
	err = e.git.Checkout(ctx, e.storage, task, func(job context.Context, checkout *gitworkspace.Checkout) error {
		tree, err := checkout.Tree()
		if err != nil {
			return err
		}
		return e.mutate(job, mutationScope{checkout: checkout}, func(tx *mutation) error {
			checkout.Repo.Apply(&e.state, request.ProjectID)
			tx.afterCommit = func() {
				created, checkout.Accepted = tree, true
				e.startProjectFilesLocked(task.Project)
			}
			return tx.commit(contracts.Event{Kind: contracts.EventGitRefsChanged, ResourceID: request.ProjectID})
		})
	})
	return created, err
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
	job, finish, err := e.git.Begin(ctx, project.ID, gitworkspace.Exclusive, "")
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
