package gitworkspace

import (
	"errors"
	"gcode/internal/storage"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
)

func (checkout *Checkout) SetStorageRoot(root string) {
	checkout.StorageRootID = root
	if !checkout.Owned {
		return
	}
	for i := range checkout.Repo.Trees {
		tree := &checkout.Repo.Trees[i]
		if tree.ID == checkout.WorktreeID {
			tree.StorageRootID = root
		}
	}
}

func (checkout *Checkout) Attach(state *contracts.Snapshot, index int) contracts.Session {
	session := &state.Sessions[index]
	session.ProjectID = checkout.ProjectID
	session.CWD, session.Branch, session.WorktreeID = checkout.CWD, checkout.Branch, checkout.WorktreeID
	session.SourceContext, session.WorktreeMissing = checkout.Source, false
	checkout.Repo.Apply(state, session.ProjectID)
	return *session
}

func RestoreManagedTrees(trees, recorded []contracts.Worktree) {
	for i, tree := range trees {
		if tree.StorageRootID != "" {
			continue
		}
		for _, old := range recorded {
			if old.StorageRootID != "" && tree.ID == old.ID && tree.Branch == old.Branch && SameRecordedPath(tree.Path, old.Path) {
				trees[i] = old
				break
			}
		}
	}
}

func Contains(tree contracts.Worktree, path string) bool {
	if path == "" || tree.Path == "" {
		return false
	}
	if relative, err := filepath.Rel(tree.Path, path); err == nil && filepath.IsLocal(relative) {
		return true
	}
	// Git can expand a Windows short name or a symlink in a project path.
	relative, err := filepath.Rel(CanonicalPath(tree.Path), CanonicalPath(path))
	return err == nil && filepath.IsLocal(relative)
}

func UsesTree(tree contracts.Worktree, session contracts.Session) bool {
	return tree.ID != "" && session.WorktreeID == tree.ID || Contains(tree, session.CWD)
}

func HasSession(sessions []contracts.Session, tree contracts.Worktree) bool {
	for _, session := range sessions {
		if UsesTree(tree, session) {
			return true
		}
	}
	return false
}

func ValidateManaged(roots *storage.Store, tree contracts.Worktree, sourceRoot string) error {
	if tree.StorageRootID == "" || tree.BaseRef == "" || !storage.ValidShortID(tree.Name) ||
		!strings.HasSuffix(tree.Branch, "/"+tree.Name) || tree.ID != WorktreeID(tree.Path) {
		return errors.New("worktree is not managed by GCode")
	}
	root, err := roots.Resolve(tree.StorageRootID)
	if err != nil {
		return err
	}
	group := ProjectName(filepath.Base(sourceRoot))
	path := filepath.Join(root, "worktrees", group, tree.Name)
	if !SamePath(tree.Path, path) {
		return errors.New("the worktree path changed")
	}
	if err := ValidateLocation(root, group, sourceRoot); err != nil {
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

type Observation struct {
	projectID, path, branch string
	trees                   []contracts.Worktree
	branches                []string
}

func Observe(project contracts.Project) Observation {
	return Observation{projectID: project.ID, path: project.Path, branch: project.Branch, trees: slices.Clone(project.Worktrees), branches: slices.Clone(project.Branches)}
}

func (o Observation) Apply(repo *Repository, state *contracts.Snapshot) bool {
	for _, p := range state.Projects {
		if p.ID != o.projectID {
			continue
		}
		if !SameRecordedPath(p.Path, o.path) || p.Branch != o.branch || !slices.Equal(p.Worktrees, o.trees) || !slices.Equal(p.Branches, o.branches) {
			return false
		}
		repo.Apply(state, p.ID)
		return true
	}
	return false
}

func (repo *Repository) Apply(state *contracts.Snapshot, projectID string) {
	if repo == nil {
		return
	}
	for i := range state.Projects {
		project := &state.Projects[i]
		if project.ID != projectID {
			continue
		}
		trees := slices.Clone(repo.Trees)
		RestoreManagedTrees(trees, project.Worktrees)
		project.GitDetected, project.Worktrees = true, trees
		for i := range project.Worktrees {
			tree := &project.Worktrees[i]
			if !tree.ReleasedAt.IsZero() && HasSession(state.Sessions, *tree) {
				tree.ReleasedAt = time.Time{}
			}
		}
		project.PullRequestsURL = repo.PullRequestsURL
		// A newly created worktree does not switch the project's main checkout.
		if SameRecordedPath(project.Path, repo.ProjectPath) {
			project.Branch = repo.ProjectBranch
		}
		project.Branches = nil
		for _, ref := range repo.Refs {
			project.Branches = append(project.Branches, ref.Name)
		}
		for key, refs := range state.RepoRefs {
			if refs.Scope.ProjectID != projectID {
				continue
			}
			refs.Rows = append([]contracts.RepoRef(nil), repo.Refs...)
			for i := range refs.Rows {
				refs.Rows[i].Current = refs.Rows[i].Name == project.Branch
			}
			state.RepoRefs[key] = refs
		}
	}
}
