package gitworkspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"gcode/internal/contracts"
)

// Forward every command to Git. Switch after Git has produced the branch
// name but before the host can ask it for HEAD in the same observation.
func TestMain(m *testing.M) {
	realGit := os.Getenv("GCODE_TEST_OBSERVE_GIT")
	name := filepath.Base(os.Args[0])
	if realGit == "" || (name != "git" && name != "git.exe") {
		os.Exit(m.Run())
	}
	args := os.Args[1:]
	cmd := exec.Command(realGit, args...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
	if err := cmd.Run(); err != nil {
		if cmd.ProcessState == nil {
			os.Exit(1)
		}
		os.Exit(cmd.ProcessState.ExitCode())
	}
	var change *exec.Cmd
	if at := slices.Index(args, "symbolic-ref"); at >= 0 && os.Remove(os.Getenv("GCODE_TEST_SWITCH_MARKER")) == nil {
		change = exec.Command(realGit, append(args[:at:at], "switch", "outside")...)
	}
	if at := slices.Index(args, "rev-parse"); at >= 0 && slices.Contains(args, "--verify") && os.Remove(os.Getenv("GCODE_TEST_ADVANCE_MARKER")) == nil {
		change = exec.Command(realGit, append(args[:at:at], "update-ref", "refs/heads/main", "outside")...)
	}
	if change != nil {
		change.Stderr = os.Stderr
		if err := change.Run(); err != nil {
			os.Exit(1)
		}
	}
	os.Exit(0)
}

func TestCheckoutSwitchInsideFinalObservation(t *testing.T) {
	dir := testRepository(t)
	git(t, dir, "commit", "--allow-empty", "-m", "first")
	git(t, dir, "switch", "-c", "outside")
	git(t, dir, "commit", "--allow-empty", "-m", "second")
	head := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "switch", "main")
	first, err := Inspect(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	name := "git"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.Link(program, filepath.Join(bin, name)); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(bin, "switch")
	t.Setenv("GCODE_TEST_OBSERVE_GIT", realGit)
	t.Setenv("GCODE_TEST_SWITCH_MARKER", marker)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	project := contracts.Project{ID: "project", Path: dir, GitDetected: true, Branch: "main"}
	for _, branch := range []string{"main", ""} {
		git(t, dir, "switch", "main")
		if err := os.WriteFile(marker, nil, 0600); err != nil {
			t.Fatal(err)
		}
		plan := contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent, Branch: branch}
		checkout, err := first.prepareCheckout(t.Context(), contracts.GeneralSettings{}, project, plan, t.TempDir())
		if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) || git(t, dir, "branch", "--show-current") != "outside" {
			t.Fatal("external switch did not occur")
		}
		if branch != "" {
			if err == nil {
				t.Errorf("accepted stale branch with source %+v and trees %+v", checkout.Source, checkout.Repo.Trees)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		state := contracts.Snapshot{Projects: []contracts.Project{project}, Sessions: []contracts.Session{{ID: "new"}}}
		s := checkout.Attach(&state, 0)
		if s.Branch != "outside" || s.SourceContext.Branch != s.Branch || s.SourceContext.HeadSHA != head ||
			state.Projects[0].Branch != s.Branch || state.Projects[0].Worktrees[0].Branch != s.Branch {
			t.Errorf("mixed branch and HEAD: %+v, %+v", s.SourceContext, state.Projects[0])
		}
	}
	git(t, dir, "switch", "main")
	advance := filepath.Join(bin, "advance")
	t.Setenv("GCODE_TEST_ADVANCE_MARKER", advance)
	if err := os.WriteFile(advance, nil, 0600); err != nil {
		t.Fatal(err)
	}
	updated, err := InspectSource(t.Context(), dir)
	if err != nil || updated.Branch != "main" || updated.Head != head {
		t.Fatalf("branch stayed on main but HEAD advanced inside observation: %+v %v", updated, err)
	}
}

func TestWorktreeIDStableAcrossCommitsButNotReplacement(t *testing.T) {
	root := testRepository(t)
	git(t, root, "commit", "--allow-empty", "-m", "initial")
	tree := filepath.Join(t.TempDir(), "linked")
	git(t, root, "worktree", "add", "-b", "topic", tree)
	id := WorktreeID(tree)
	info, err := os.Stat(filepath.Join(tree, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	git(t, tree, "switch", "-c", "changed")
	git(t, tree, "commit", "--allow-empty", "-m", "after switch")
	repo, err := InspectSource(t.Context(), tree)
	if err != nil || id == "" || repo.worktreeID != id {
		t.Fatalf("a commit changed registration %q: %+v %v", id, repo, err)
	}
	git(t, root, "worktree", "remove", tree)
	git(t, root, "worktree", "add", tree, "changed")
	if err := os.Chtimes(filepath.Join(tree, ".git"), info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	replacement, err := InspectSource(t.Context(), tree)
	if err != nil || replacement.worktreeID == id || replacement.Head != repo.Head || replacement.Branch != repo.Branch {
		t.Fatalf("same branch, HEAD and mtime must not transfer identity %q: %+v %v", id, replacement, err)
	}
}
