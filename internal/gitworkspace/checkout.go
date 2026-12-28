package gitworkspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/repohost"
	"gcode/internal/storage"
)

type Repository struct {
	PullRequestsURL    string
	Root, Branch, Head string
	worktreeID         string
	ProjectPath        string
	ProjectBranch      string
	Refs               []contracts.RepoRef
	Trees              []contracts.Worktree
}

type Checkout struct {
	CWD, Branch, WorktreeID string
	ProjectID, ProjectPath  string
	StorageRootID           string
	Source                  *contracts.ConversationSourceContext
	Repo                    *Repository
	Owned, Accepted         bool
	followCurrent           bool
	baseSHA                 string
}

func CanonicalPath(path string) string {
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if filepath.VolumeName(path) != "" {
		path = strings.ToLower(path)
	}
	return path
}

func SamePath(left, right string) bool {
	return CanonicalPath(left) == CanonicalPath(right)
}

func SameRecordedPath(left, right string) bool {
	left, right = filepath.Clean(left), filepath.Clean(right)
	if filepath.VolumeName(left) != "" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func Inspect(ctx context.Context, directory string) (*Repository, error) {
	repo, err := inspect(ctx, directory, true)
	if err != nil {
		return nil, err
	}
	for i, ref := range repo.Refs {
		for _, tree := range repo.Trees {
			if tree.Branch == ref.Name {
				repo.Refs[i].WorktreePath = tree.Path
				break
			}
		}
	}
	return repo, nil
}

func (repo *Repository) readRefs(ctx context.Context, directory string) error {
	repo.ProjectPath, repo.ProjectBranch = directory, repo.Branch
	if remote, err := Output(ctx, directory, "config", "--get", "remote.origin.url"); err == nil {
		repo.PullRequestsURL = repohost.PullRequestsURL(remote)
	}
	refs, err := Output(ctx, directory, "for-each-ref", "--format=%(refname)", "refs/heads")
	if err != nil {
		return err
	}
	for _, name := range strings.Split(refs, "\n") {
		name = strings.TrimPrefix(strings.TrimSpace(name), "refs/heads/")
		if name == "" {
			continue
		}
		repo.Refs = append(repo.Refs, contracts.RepoRef{Name: name, Current: name == repo.Branch})
	}
	return nil
}

type CheckoutRequest struct {
	ID       string
	RootID   string
	Project  contracts.Project
	Settings contracts.GeneralSettings
	Plan     contracts.CheckoutPlan
}

func (o *Operations) Checkout(ctx context.Context, roots *storage.Store, request CheckoutRequest, accept func(context.Context, *Checkout) error) error {
	job, finish, err := o.Begin(ctx, request.Project.ID, Prepare, request.ID)
	if err != nil {
		return err
	}
	defer finish()
	dir, err := roots.Resolve(request.RootID)
	if err != nil {
		return err
	}
	checkout, err := PrepareCheckout(job, request.Settings, request.Project, request.Plan, dir)
	if err == nil {
		checkout.SetStorageRoot(request.RootID)
		err = accept(job, checkout)
	}
	if err == nil && checkout.Owned && !checkout.Accepted {
		err = errors.New("the operation did not accept the prepared checkout")
	}
	if err != nil {
		return errors.Join(err, Cleanup(checkout))
	}
	return nil
}

func (c *Checkout) Tree() (contracts.Worktree, error) {
	if c.Repo != nil {
		for _, tree := range c.Repo.Trees {
			if tree.ID == c.WorktreeID {
				return tree, nil
			}
		}
	}
	return contracts.Worktree{}, errors.New("new worktree is unavailable")
}

// A prepared checkout can wait on the host's mutation gate. Resolve a
// changed implicit selection before creating any conversation records.
func (c *Checkout) Confirm(ctx context.Context) error {
	if c.Repo == nil {
		return nil
	}
	binding := WorktreeBinding{Root: c.Repo.Root, ID: c.Repo.worktreeID}
	matched, err := c.Repo.readWorktrees(ctx, c.CWD, false)
	if err != nil {
		return err
	}
	if err := binding.Verify(ctx, c.CWD); err != nil {
		return err
	}
	if matched {
		return nil
	}
	if !c.followCurrent {
		return errors.New("the selected checkout changed; refresh repository refs")
	}
	current, err := Inspect(ctx, c.CWD)
	if err != nil {
		return err
	}
	if current.worktreeID != binding.ID {
		return ErrWorktreeChanged
	}
	c.Branch, c.Repo, c.Source = current.Branch, current, current.Source(c.CWD)
	return nil
}

func PrepareCheckout(ctx context.Context, general contracts.GeneralSettings, project contracts.Project, plan contracts.CheckoutPlan, dataDirectory string) (*Checkout, error) {
	repo, err := Inspect(ctx, project.Path)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if plan.Kind == contracts.CheckoutCurrent && plan.Branch == "" && allowPlainProject(project, err) {
			// Plain directories remain valid projects. Other checkout choices
			// require Git and must never silently fall back to this directory.
			return &Checkout{ProjectID: project.ID, ProjectPath: project.Path, CWD: project.Path}, nil
		}
		return nil, err
	}
	return repo.prepareCheckout(ctx, general, project, plan, dataDirectory)
}

func (repo *Repository) prepareCheckout(ctx context.Context, general contracts.GeneralSettings,
	project contracts.Project, plan contracts.CheckoutPlan, dataDirectory string,
) (*Checkout, error) {
	if recorded := ProjectBinding(project); recorded.ID != "" && recorded.ID != repo.worktreeID {
		return nil, ErrWorktreeChanged
	}
	checkout := &Checkout{ProjectID: project.ID, ProjectPath: project.Path, CWD: project.Path, Branch: plan.Branch}
	switch plan.Kind {
	case contracts.CheckoutCurrent:
		checkout.followCurrent = plan.Branch == ""
		if plan.Branch != "" && plan.Branch != repo.Branch {
			return nil, errors.New("the selected branch changed; refresh repository refs")
		}
	case contracts.CheckoutReuse:
		for _, recorded := range project.Worktrees {
			if SameRecordedPath(recorded.Path, plan.Path) && recorded.ID != "" {
				if plan.WorktreeID != "" && plan.WorktreeID != recorded.ID {
					return nil, ErrWorktreeChanged
				}
				plan.WorktreeID = recorded.ID
				break
			}
		}
		for _, tree := range repo.Trees {
			if SamePath(tree.Path, plan.Path) && tree.Branch == plan.Branch {
				if tree.ID == "" || plan.WorktreeID != "" && plan.WorktreeID != tree.ID {
					return nil, ErrWorktreeChanged
				}
				checkout.CWD, checkout.WorktreeID = tree.Path, tree.ID
				break
			}
		}
		if checkout.WorktreeID == "" {
			return nil, errors.New("the selected worktree no longer belongs to this repository")
		}
	case contracts.CheckoutNew:
		base := plan.Base
		if base == "" {
			base = "HEAD"
		}
		sha, err := Output(ctx, project.Path, "rev-parse", "--verify", "--end-of-options", base+"^{commit}")
		if err != nil {
			return nil, err
		}
		projectName := ProjectName(filepath.Base(repo.Root))
		parent := filepath.Join(dataDirectory, "worktrees", projectName)
		if err := ValidateLocation(dataDirectory, projectName, repo.Root); err != nil {
			return nil, err
		}
		worktrees, err := OpenWorktreeParent(dataDirectory, projectName)
		if err != nil {
			return nil, err
		}
		defer worktrees.Close()
		var name string
		for {
			name = storage.NewShortID()
			checkout.CWD = filepath.Join(parent, name)
			if err := worktrees.Mkdir(name, 0700); errors.Is(err, os.ErrExist) {
				continue
			} else if err != nil {
				return nil, fmt.Errorf("reserve worktree directory: %w", err)
			}
			break
		}
		checkout.Branch = general.WorktreeBranchName(name)
		checkout.baseSHA = sha
		if _, err := Output(ctx, project.Path, "show-ref", "--verify", "--quiet", "refs/heads/"+checkout.Branch); err == nil {
			_ = worktrees.Remove(name)
			return nil, errors.New("new worktree branch already exists")
		}
		checkout.Owned = true
		if _, err := Output(ctx, project.Path, "worktree", "add", "-b", checkout.Branch, "--", checkout.CWD, sha); err != nil {
			// An empty reservation can be removed safely. If Git or another
			// process added content, the normal ownership checks retain it.
			_ = worktrees.Remove(name)
			return checkout, err
		}
		checkout.WorktreeID = WorktreeID(checkout.CWD)
	default:
		return nil, errors.New("unknown checkout kind")
	}
	selected, err := Inspect(ctx, checkout.CWD)
	if err != nil {
		return checkout, err
	}
	if checkout.Branch != "" && checkout.Branch != selected.Branch {
		return checkout, errors.New("the selected branch changed; refresh repository refs")
	}
	expectedID := repo.worktreeID
	if plan.Kind != contracts.CheckoutCurrent {
		expectedID = checkout.WorktreeID
		if !SamePath(selected.Root, checkout.CWD) {
			return checkout, ErrWorktreeChanged
		}
		if err := verifyRepository(ctx, project.Path, checkout.CWD); err != nil {
			return checkout, err
		}
		selected.ProjectPath, selected.ProjectBranch = project.Path, repo.Branch
	}
	if selected.worktreeID != expectedID {
		return checkout, ErrWorktreeChanged
	}
	if plan.Kind == contracts.CheckoutNew {
		baseRef := strings.TrimPrefix(plan.Base, "refs/heads/")
		if baseRef == "" || baseRef == "HEAD" {
			baseRef = repo.Branch
		}
		if !slices.ContainsFunc(repo.Refs, func(ref contracts.RepoRef) bool { return ref.Name == baseRef }) {
			baseRef = repo.Branch
		}
		for i := range selected.Trees {
			if selected.Trees[i].ID == checkout.WorktreeID {
				selected.Trees[i].BaseRef = baseRef
			}
		}
	}
	checkout.Branch, checkout.Repo, checkout.Source = selected.Branch, selected, selected.Source(checkout.CWD)
	return checkout, nil
}

// Keep repository names recognizable while producing one portable path component.
// The random checkout ID, not this display grouping, provides uniqueness.
func ProjectName(name string) string {
	var safe strings.Builder
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.' {
			r = '-'
		}
		if safe.Len()+utf8.RuneLen(r) > 100 {
			break
		}
		safe.WriteRune(r)
	}
	name = strings.Trim(safe.String(), ".-")
	if name == "" {
		return "project"
	}
	// Windows reserves these names even when followed by a file extension.
	stem, _, _ := strings.Cut(strings.ToLower(name), ".")
	if stem == "con" || stem == "prn" || stem == "aux" || stem == "nul" ||
		(len(stem) == 4 && (strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt")) && stem[3] >= '1' && stem[3] <= '9') {
		name = "_" + name
	}
	return name
}

func ValidateLocation(dataDirectory, projectName, repoRoot string) error {
	if !filepath.IsAbs(dataDirectory) {
		return errors.New("worktree data directory must be an existing absolute directory")
	}
	dataRoot, err := filepath.EvalSymlinks(dataDirectory)
	if err != nil {
		return fmt.Errorf("resolve worktree data directory: %w", err)
	}
	repoRoot, err = filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return fmt.Errorf("resolve source repository root: %w", err)
	}
	repoInfo, err := os.Stat(repoRoot)
	if err != nil {
		return fmt.Errorf("access source repository root: %w", err)
	}
	// Only the source checkout's actual top-level is the repository boundary.
	// A shared Git common-dir can live separately from every checkout, so its
	// parent must not be treated as a working directory.
	// Compare file identities: EvalSymlinks can retain different spellings of
	// the same directory on case-insensitive filesystems.
	// The grouping need not exist: openWorktreeParent rejects links in both
	// managed components before using them, so inspect ancestors without creation.
	parent := filepath.Join(dataRoot, "worktrees", projectName)
	for ancestor := parent; ; ancestor = filepath.Dir(ancestor) {
		info, err := os.Stat(ancestor)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("access worktree directory ancestor %q: %w", ancestor, err)
		}
		if err == nil && os.SameFile(repoInfo, info) {
			return fmt.Errorf("new worktree directory %q must be outside source repository %q", parent, repoRoot)
		}
		if filepath.Dir(ancestor) == ancestor {
			break
		}
	}
	return nil
}

func OpenWorktreeParent(dataDirectory, projectName string) (*os.Root, error) {
	if projectName == "" || projectName == "." || !filepath.IsLocal(projectName) || strings.ContainsAny(projectName, `/\`) {
		return nil, errors.New("invalid worktree project directory name")
	}
	info, err := os.Stat(dataDirectory)
	if err != nil {
		return nil, fmt.Errorf("access worktree data directory: %w", err)
	}
	if !filepath.IsAbs(dataDirectory) || !info.IsDir() {
		return nil, errors.New("worktree data directory must be an existing absolute directory")
	}
	root, err := os.OpenRoot(dataDirectory)
	if err != nil {
		return nil, fmt.Errorf("open worktree data directory: %w", err)
	}
	defer root.Close()
	if err := root.Mkdir("worktrees", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("create worktree parent: %w", err)
	}
	parent, err := storage.OpenRealDirectory(root, "worktrees")
	if err != nil {
		return nil, fmt.Errorf("open worktree parent: %w", err)
	}
	defer parent.Close()
	if err := parent.Mkdir(projectName, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("create worktree project directory: %w", err)
	}
	folder, err := storage.OpenRealDirectory(parent, projectName)
	if err != nil {
		return nil, fmt.Errorf("open worktree project directory: %w", err)
	}
	return folder, nil
}

// Only a checkout created by this dispatch and not accepted by a persisted run
// is eligible. Never force deletion or remove an existing/reused worktree.
func Cleanup(checkout *Checkout) error {
	if checkout == nil || !checkout.Owned || checkout.Accepted {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	retained := func(cause error) error {
		return fmt.Errorf("unaccepted checkout retained at %q on branch %q: %w", checkout.CWD, checkout.Branch, cause)
	}
	if info, err := os.Lstat(checkout.CWD); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || checkout.WorktreeID == "" || WorktreeID(checkout.CWD) != checkout.WorktreeID {
			return retained(errors.New("checkout directory identity changed"))
		}
		if err := RemoveClean(ctx, checkout.ProjectPath, checkout.CWD, checkout.Branch, checkout.baseSHA); err != nil {
			return retained(err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return retained(err)
	}
	head, err := Output(ctx, checkout.ProjectPath, "rev-parse", "--verify", "refs/heads/"+checkout.Branch)
	if err != nil {
		return nil // Git failed before creating the branch.
	}
	if head != checkout.baseSHA {
		return retained(errors.New("branch has new commits"))
	}
	// Compare-and-delete the branch at its exact original commit. Unlike -D,
	// this cannot remove a branch after another process advances its ref.
	if _, err := Output(ctx, checkout.ProjectPath, "update-ref", "-d", "refs/heads/"+checkout.Branch, checkout.baseSHA); err != nil {
		return retained(err)
	}
	return nil
}
