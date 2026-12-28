package gitworkspace

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestCommitRejectsHookChangesBeforePublication(t *testing.T) {
	for _, tc := range []struct {
		name, cmd string
		all       bool
	}{
		{"staged", "git add -- extra", false},
		{"all", "printf replaced > a && git add -- a", true},
		{"other parent", "git update-ref refs/heads/main HEAD^", true},
		{"other branch same parent", "git symbolic-ref HEAD refs/heads/other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := testRepository(t)
			git(t, root, "commit", "--allow-empty", "-m", "initial")
			git(t, root, "commit", "--allow-empty", "-m", "second")
			head := git(t, root, "rev-parse", "HEAD")
			git(t, root, "branch", "other")
			git(t, root, "config", "core.hooksPath", ".git/hooks")
			write(t, root, "a", "confirmed")
			git(t, root, "add", "a")
			write(t, root, "extra", "unselected")
			hook := "#!/bin/sh\nset -e\n" + tc.cmd + "\nprintf yes > .git/ran\n"
			if err := os.WriteFile(filepath.Join(root, ".git/hooks/pre-commit"), []byte(hook), 0700); err != nil {
				t.Fatal(err)
			}
			status, err := Status(t.Context(), root)
			if err != nil {
				t.Fatal(err)
			}
			before := readGitFile(t, root, ".git/index")
			result, err := Commit(t.Context(), root, contracts.GitCommitRequest{Message: "frozen", Revision: status.Revision, IncludeAll: tc.all})
			if string(readGitFile(t, root, ".git/ran")) != "yes" {
				t.Fatal("hook was not run")
			}
			if err == nil || result.SHA != "" {
				t.Fatalf("published despite a changed tree, branch or parent: %v %v", result, err)
			}
			if !bytes.Equal(before, readGitFile(t, root, ".git/index")) {
				t.Fatal("failed commit replaced index")
			}
			main := head
			if tc.name == "other parent" {
				main = git(t, root, "rev-parse", "other^")
			}
			if git(t, root, "rev-parse", "main") != main || git(t, root, "rev-parse", "other") != head {
				t.Fatal("unexpected ref update")
			}
		})
	}
}

func TestCommitKeepsMessageHooksAndSigning(t *testing.T) {
	root := testRepository(t)
	git(t, root, "config", "core.hooksPath", ".git/hooks")
	for name, body := range map[string]string{
		"prepare-commit-msg": "test \"$2\" = message && echo prepared >> \"$1\"",
		"commit-msg":         "echo checked >> \"$1\"",
	} {
		if err := os.WriteFile(filepath.Join(root, ".git/hooks", name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(t, root, "a", "first")
	s, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	cmd := contracts.GitCommitRequest{Message: "subject", Revision: s.Revision, IncludeAll: true}
	git(t, root, "config", "commit.gpgSign", "true")
	git(t, root, "config", "gpg.program", "gcode-missing-signing-tool")
	if _, err := Commit(t.Context(), root, cmd); err == nil {
		t.Fatal("bypassed signing")
	}
	git(t, root, "config", "commit.gpgSign", "false")
	if _, err := Commit(t.Context(), root, cmd); err != nil {
		t.Fatal(err)
	}
	if message := git(t, root, "log", "-1", "--format=%B"); strings.TrimSpace(message) != "subject\nprepared\nchecked" {
		t.Fatalf("message=%q", message)
	}
}

func TestCommitPostHookCancellationDoesNotLoseResult(t *testing.T) {
	root := testRepository(t)
	git(t, root, "config", "core.hooksPath", ".git/hooks")
	write(t, root, "a", "first")
	s, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, ".git", "published")
	if err := os.WriteFile(filepath.Join(root, ".git/hooks/post-commit"), []byte("#!/bin/sh\nprintf yes > .git/published\nexec sleep 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := os.Stat(marker); err == nil {
					cancel()
					return
				}
			}
		}
	}()
	result, err := Commit(ctx, root, contracts.GitCommitRequest{Message: "publish", Revision: s.Revision, IncludeAll: true})
	cancel()
	<-done
	if string(readGitFile(t, root, ".git/published")) != "yes" || err != nil || result.SHA != git(t, root, "rev-parse", "HEAD") || git(t, root, "status", "--porcelain") != "" {
		t.Fatalf("committed result or index lost: %v %v", result, err)
	}
}

func TestCommitRejectsUnfinishedMerge(t *testing.T) {
	root := testRepository(t)
	git(t, root, "commit", "--allow-empty", "-m", "base")
	head := git(t, root, "rev-parse", "HEAD")
	write(t, root, "a", "proposed")
	git(t, root, "add", "a")
	s, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, ".git/MERGE_HEAD", head+"\n")
	before := readGitFile(t, root, ".git/index")
	if _, err = Commit(t.Context(), root, contracts.GitCommitRequest{Message: "bad parent", Revision: s.Revision}); err == nil || !strings.Contains(err.Error(), "MERGE_HEAD") {
		t.Fatalf("accepted unfinished merge: %v", err)
	}
	if git(t, root, "rev-parse", "HEAD") != head || !bytes.Equal(before, readGitFile(t, root, ".git/index")) {
		t.Fatal("ordinary commit changed unfinished merge")
	}
}

func TestCommitChecksWorktreeRegistrationWhileHeadLocked(t *testing.T) {
	root := testRepository(t)
	git(t, root, "commit", "--allow-empty", "-m", "base")
	tree := filepath.Join(t.TempDir(), "linked")
	git(t, root, "worktree", "add", "-b", "linked", tree)
	git(t, root, "config", "core.hooksPath", filepath.ToSlash(filepath.Join(root, ".git", "hooks")))
	head := git(t, tree, "rev-parse", "HEAD")
	write(t, tree, "a", "pending")
	git(t, tree, "add", "a")
	s, err := Status(t.Context(), tree)
	if err != nil {
		t.Fatal(err)
	}
	before := WorktreeID(tree)
	hook := "#!/bin/sh\nset -e\ncp .git registration.copy\nmv -f registration.copy .git\n"
	if err := os.WriteFile(filepath.Join(root, ".git/hooks/pre-commit"), []byte(hook), 0700); err != nil {
		t.Fatal(err)
	}
	result, err := Commit(t.Context(), tree, contracts.GitCommitRequest{Revision: s.Revision, Message: "stop"})
	if !errors.Is(err, ErrWorktreeChanged) || result.SHA != "" || WorktreeID(tree) == before {
		t.Fatalf("registration not checked: %v %v", result, err)
	}
	if git(t, tree, "rev-parse", "HEAD") != head || git(t, tree, "show", ":a") != "pending" {
		t.Fatal("worktree replacement lost HEAD or staged data")
	}
}
