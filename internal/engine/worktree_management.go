package engine

import (
	"context"
	"errors"
	"fmt"
	sessionstore "gcode/internal/session/store"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
)

func (checkout *checkoutResult) setStorageRoot(root string) {
	checkout.storageRootID = root
	if !checkout.owned {
		return
	}
	for i := range checkout.repo.trees {
		tree := &checkout.repo.trees[i]
		if tree.ID == checkout.worktreeID {
			tree.StorageRootID = root
		}
	}
}

func restoreManagedTrees(trees, recorded []contracts.Worktree) {
	for i, tree := range trees {
		if tree.StorageRootID != "" {
			continue
		}
		for _, old := range recorded {
			if old.StorageRootID != "" && tree.ID == old.ID && tree.Branch == old.Branch && sameRecordedPath(tree.Path, old.Path) {
				trees[i] = old
				break
			}
		}
	}
}

func treeContains(tree contracts.Worktree, path string) bool {
	if path == "" || tree.Path == "" {
		return false
	}
	relative, err := filepath.Rel(tree.Path, path)
	return err == nil && filepath.IsLocal(relative)
}

func sessionUsesTree(tree contracts.Worktree, session contracts.Session) bool {
	return tree.ID != "" && session.WorktreeID == tree.ID || treeContains(tree, session.CWD)
}

func (e *Engine) treeHasSessionLocked(tree contracts.Worktree) bool {
	for _, session := range e.state.Sessions {
		if sessionUsesTree(tree, session) {
			return true
		}
	}
	return false
}

func (e *Engine) treeInUseLocked(tree contracts.Worktree) bool {
	if e.treeHasSessionLocked(tree) {
		return true
	}
	for _, terminal := range e.state.Terminals {
		if e.terminals[terminal.ID] != nil && treeContains(tree, terminal.CWD) {
			return true
		}
	}
	for _, project := range e.state.Projects {
		if treeContains(tree, project.Path) {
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
			if tree.StorageRootID == "" || !sessionUsesTree(tree, session) || e.treeHasSessionLocked(tree) || tree.ReleasedAt.Equal(now) {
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

func (e *Engine) managedWorktreeLocation(tree contracts.Worktree, sourceRoot string) error {
	if tree.StorageRootID == "" || tree.BaseRef == "" || !sessionstore.ValidSessionDirectoryID(tree.Name) || len(tree.Name) != 12 ||
		!strings.HasSuffix(tree.Branch, "/"+tree.Name) || tree.ID != worktreeIdentity(tree.Path) {
		return errors.New("worktree is not managed by GCode")
	}
	root, err := e.storage.Resolve(tree.StorageRootID)
	if err != nil {
		return err
	}
	group := worktreeProjectName(filepath.Base(sourceRoot))
	path := filepath.Join(root, "worktrees", group, tree.Name)
	if !sameCheckoutPath(tree.Path, path) {
		return errors.New("the worktree path changed")
	}
	if err := validateWorktreeLocation(root, group, sourceRoot); err != nil {
		return err
	}
	if gitfile, err := os.Lstat(filepath.Join(path, ".git")); err != nil || !gitfile.Mode().IsRegular() {
		return errors.New("the linked checkout registration changed")
	}
	for _, path := range []string{filepath.Join(root, "worktrees"), filepath.Dir(path), path} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("the managed worktree path is unavailable")
		}
	}
	return nil
}

func (e *Engine) ListWorktrees(ctx context.Context, request contracts.WorktreeListRequest) ([]contracts.WorktreeStatus, error) {
	e.mu.Lock()
	project, err := e.worktreeProjectLocked(ctx, request.ProjectID)
	if err != nil {
		e.mu.Unlock()
		return nil, err
	}
	job, finish := e.gitOperationLocked(ctx)
	e.mu.Unlock()
	defer finish()
	repo, err := inspectGit(job, project.Path)
	if err != nil {
		return nil, err
	}
	restoreManagedTrees(repo.trees, project.Worktrees)
	rows := make([]contracts.WorktreeStatus, 0, len(repo.trees))
	for i, tree := range repo.trees {
		row, err := gitworkspace.State(job, project.Path, tree)
		if job.Err() != nil {
			return nil, job.Err()
		}
		switch {
		case i == 0 || sameCheckoutPath(tree.Path, repo.root):
			row.Protection = contracts.WorktreePrimary
		case err != nil:
			row.Protection = contracts.WorktreeUnavailable
		case tree.StorageRootID == "":
			row.Protection = contracts.WorktreeExternal
		case e.managedWorktreeLocation(tree, repo.root) != nil:
			row.Protection = contracts.WorktreeUnavailable
		}
		rows = append(rows, row)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	latest, err := e.worktreeProjectLocked(ctx, project.ID)
	if err != nil || !sameRecordedPath(latest.Path, project.Path) {
		return nil, errors.New("the selected project changed")
	}
	for i := range rows {
		row := &rows[i]
		for _, s := range e.state.Sessions {
			if sessionUsesTree(row.Worktree, s) {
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
	checkout, err := prepareCheckout(job, settings, project, plan, root)
	if err != nil {
		return created, errors.Join(err, cleanupUnacceptedCheckout(checkout))
	}
	checkout.setStorageRoot(rootID)
	for _, tree := range checkout.repo.trees {
		if tree.ID == checkout.worktreeID {
			created = tree
			break
		}
	}
	if created.ID == "" {
		return created, errors.Join(errors.New("new worktree is unavailable"), cleanupUnacceptedCheckout(checkout))
	}
	e.mu.Lock()
	current, err := e.worktreeProjectLocked(job, project.ID)
	if err == nil && !sameRecordedPath(current.Path, project.Path) {
		err = errors.New("project changed while creating a worktree")
	}
	if err == nil {
		projects := slices.Clone(e.state.Projects)
		refs := maps.Clone(e.state.RepoRefs)
		for key, row := range refs {
			row.Rows = slices.Clone(row.Rows)
			refs[key] = row
		}
		e.applyGitProjectLocked(project.ID, checkout.repo)
		if err = e.persistLocked(); err != nil {
			e.state.Projects, e.state.RepoRefs = projects, refs
		} else {
			checkout.accepted = true
			e.startProjectFilesLocked(current)
			e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged})
		}
	}
	e.mu.Unlock()
	if err != nil {
		return contracts.Worktree{}, errors.Join(err, cleanupUnacceptedCheckout(checkout))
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
	repo, err := inspectGit(job, project.Path)
	if err != nil {
		return err
	}
	restoreManagedTrees(repo.trees, project.Worktrees)
	index := slices.IndexFunc(repo.trees, func(tree contracts.Worktree) bool { return tree.ID == request.WorktreeID })
	if index <= 0 || sameCheckoutPath(repo.trees[index].Path, repo.root) {
		return errors.New("only a linked worktree can be removed")
	}
	tree := repo.trees[index]
	if err := e.managedWorktreeLocation(tree, repo.root); err != nil {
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
	if !sameRecordedPath(current.Path, project.Path) || !slices.Contains(current.Worktrees, tree) || e.treeInUseLocked(tree) {
		return errors.New("the worktree is in use or changed")
	}
	if !released.IsZero() && (!tree.ReleasedAt.Equal(released) || !retentionDue(now, released, e.state.Settings.General.WorktreeCleanupAfter)) {
		return errors.New("worktree retention changed")
	}
	paths := e.liveCheckoutPathsLocked()
	if err := e.withStateUnlocked(true, func() error {
		if err := e.managedWorktreeLocation(tree, repo.root); err != nil {
			return err
		}
		canonical := tree
		canonical.Path = canonicalCheckoutPath(tree.Path)
		for path := range paths {
			if treeContains(canonical, canonicalCheckoutPath(path)) {
				return errors.New("the worktree is in use")
			}
		}
		return gitworkspace.RemoveClean(job, project.Path, tree.Path, tree.Branch, row.Head)
	}); err != nil {
		return err
	}
	repo.trees = slices.Delete(repo.trees, index, index+1)
	for i := range repo.refs {
		if sameRecordedPath(repo.refs[i].WorktreePath, tree.Path) {
			repo.refs[i].WorktreePath = ""
		}
	}
	e.applyGitProjectLocked(project.ID, repo)
	err = e.persistLocked()
	e.startProjectFilesLocked(current)
	e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged})
	return err
}

func retentionDue(now, since time.Time, after string) bool {
	days := contracts.RetentionDays(after)
	return days > 0 && !since.IsZero() && !since.Add(time.Duration(days)*24*time.Hour).After(now)
}
