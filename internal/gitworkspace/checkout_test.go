package gitworkspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestCheckoutCurrentRechecksSelectionBeforeAttach(t *testing.T) {
	dir := testRepository(t)
	git(t, dir, "commit", "--allow-empty", "-m", "initial")
	project := contracts.Project{ID: "project", Path: dir, GitDetected: true, Branch: "main"}
	first, err := Inspect(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "switch", "-c", "outside")
	git(t, dir, "commit", "--allow-empty", "-m", "after switch")
	head := git(t, dir, "rev-parse", "HEAD")

	plan := contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent, Branch: "main"}
	if _, err := first.prepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir()); err == nil {
		t.Error("stale explicit branch reached checkout acceptance")
	}
	plan.Branch = ""
	checkout, err := first.prepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := contracts.Snapshot{Projects: []contracts.Project{project}, Sessions: []contracts.Session{{ID: "new"}}}
	session := checkout.Attach(&state, 0)
	source := session.SourceContext
	if session.Branch != "outside" || state.Projects[0].Branch != "outside" || source == nil ||
		source.Branch != "outside" || source.HeadSHA != head || session.WorktreeID != "" {
		t.Fatalf("mixed observations: session=%q project=%q source=%+v", session.Branch, state.Projects[0].Branch, source)
	}
}

func TestCheckoutReuseRechecksSelectionBeforeAttach(t *testing.T) {
	dir := testRepository(t)
	git(t, dir, "commit", "--allow-empty", "-m", "initial")
	tree := filepath.Join(t.TempDir(), "linked")
	git(t, dir, "worktree", "add", "-b", "topic", tree)
	stamp := time.Unix(1700000000, 0)
	if err := os.Chtimes(filepath.Join(tree, ".git"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	project := contracts.Project{ID: "project", Path: dir, GitDetected: true, Branch: "main"}
	first, err := Inspect(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	plan := contracts.CheckoutPlan{Kind: contracts.CheckoutReuse, Branch: "topic", Path: tree}
	git(t, tree, "switch", "-c", "outside")
	if _, err := first.prepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir()); err == nil {
		t.Error("accepted a reused worktree now on another branch")
	}
	git(t, dir, "worktree", "remove", tree)
	git(t, dir, "worktree", "add", tree, "topic")
	if _, err := first.prepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir()); err == nil {
		t.Error("accepted a different registration at the same path and branch")
	}
	project.Worktrees = first.Trees
	if _, err := PrepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir()); err == nil {
		t.Error("reused a replaced checkout from the old project list without an explicit ID")
	}
}

func TestWorktreeAliasKeepsRecordedIdentity(t *testing.T) {
	dir := testRepository(t)
	git(t, dir, "commit", "--allow-empty", "-m", "initial")
	parent := t.TempDir()
	tree := filepath.Join(parent, "linked")
	git(t, dir, "worktree", "add", "-b", "topic", tree)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Skipf("directory links unavailable: %v", err)
	}
	project := contracts.Project{ID: "project", Path: dir, GitDetected: true}
	repo, err := Inspect(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	project.Worktrees = repo.Trees
	path := filepath.Join(alias, "linked")
	plan := contracts.CheckoutPlan{Kind: contracts.CheckoutReuse, Branch: "topic", Path: path}
	if _, err := PrepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "worktree", "remove", tree)
	git(t, dir, "worktree", "add", tree, "topic")
	if _, err := PrepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir()); !errors.Is(err, ErrWorktreeChanged) {
		t.Fatalf("replaced worktree accepted through directory alias: %v", err)
	}
	project.Path = path
	if err := ProjectBinding(project).Check(); !errors.Is(err, ErrWorktreeChanged) {
		t.Fatalf("project alias lost its recorded identity: %v", err)
	}
}

func TestPlainProjectWithoutGitDuringDiscovery(t *testing.T) {
	plain := t.TempDir()
	root := testRepository(t)
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		name, path   string
		known, allow bool
	}{
		{"ordinary", plain, false, true},
		{"known checkout", plain, true, false},
		{"repository", root, false, false},
		{"inside repository", sub, false, false},
		{"removed", filepath.Join(plain, "missing"), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := contracts.Project{ID: "project", Path: tc.path, GitDetected: tc.known, FilesState: contracts.LoadLoading}
			session := contracts.Session{ProjectID: project.ID, CWD: project.Path}
			next, runErr := PrepareWorkspace(t.Context(), session, project, false)
			plan := contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent}
			selection, checkoutErr := PrepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir())
			if !tc.allow {
				if !errors.Is(runErr, exec.ErrNotFound) || !errors.Is(checkoutErr, exec.ErrNotFound) {
					t.Fatalf("missing Git during discovery: run=%v, checkout=%v", runErr, checkoutErr)
				}
				return
			}
			if runErr != nil || checkoutErr != nil || next.CWD != plain || next.SourceContext != nil || selection.CWD != plain || selection.Repo != nil {
				t.Fatalf("ordinary project lost its directory: run=%v checkout=%v", runErr, checkoutErr)
			}
			plan.Branch = "main"
			if _, err := PrepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir()); !errors.Is(err, exec.ErrNotFound) {
				t.Fatalf("explicit branch accepted without Git: %v", err)
			}
		})
	}
}
