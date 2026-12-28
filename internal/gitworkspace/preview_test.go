package gitworkspace

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestPreviewRevisionRejectsReplacedWorktree(t *testing.T) {
	root := testRepository(t)
	git(t, root, "commit", "--allow-empty", "-m", "base")
	tree := filepath.Join(t.TempDir(), "checkout")
	git(t, root, "worktree", "add", "-b", "topic", tree)
	write(t, tree, "draft", "same content")
	first, err := Status(t.Context(), tree)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(tree, "draft")); err != nil {
		t.Fatal(err)
	}
	git(t, root, "worktree", "remove", tree)
	git(t, root, "worktree", "add", tree, "topic")
	write(t, tree, "draft", "same content")
	next, err := Status(t.Context(), tree)
	if err != nil || first.Revision == next.Revision {
		t.Fatalf("replacement retained the preview: %+v, %v", next, err)
	}
	_, err = Commit(t.Context(), tree, contracts.GitCommitRequest{Revision: first.Revision, IncludeAll: true, Message: "old checkout"})
	if err == nil || !strings.Contains(err.Error(), "refresh") {
		t.Fatalf("accepted a selection from another worktree registration: %v", err)
	}
}

func TestPreviewStaleCommitDoesNotStoreUnapprovedBlobs(t *testing.T) {
	root := testRepository(t)
	git(t, root, "commit", "--allow-empty", "-m", "base")
	head := git(t, root, "rev-parse", "HEAD")
	write(t, root, "a", "confirmed staged content")
	git(t, root, "add", "a")
	index := readGitFile(t, root, ".git/index")
	write(t, root, "draft", "review only")
	reviewed := git(t, root, "hash-object", "draft")
	status, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "draft", "never approved")
	unapproved := git(t, root, "hash-object", "draft")
	req := contracts.GitCommitRequest{Revision: status.Revision, IncludeAll: true, Message: "save"}
	if _, err := Commit(t.Context(), root, req); err == nil || !strings.Contains(err.Error(), "refresh") {
		t.Fatalf("stale commit was not rejected: %v", err)
	}
	for _, id := range []string{reviewed, unapproved} {
		if _, err := Output(t.Context(), root, "cat-file", "-e", id); err == nil {
			t.Fatalf("preview or validation leaked blob %s", id)
		}
	}
	if !bytes.Equal(index, readGitFile(t, root, ".git/index")) || git(t, root, "rev-parse", "HEAD") != head {
		t.Fatal("rejection changed user index or HEAD")
	}
	if dirs, err := filepath.Glob(filepath.Join(root, ".git", "gcode-stage-*")); err != nil || len(dirs) != 0 {
		t.Fatalf("quarantine not removed: %v %v", dirs, err)
	}
}

func TestPreviewStagedSelectionSurvivesUnavailableWorkingFiles(t *testing.T) {
	for _, name := range []string{"unborn nested repository", "required clean filter"} {
		t.Run(name, func(t *testing.T) {
			root := testRepository(t)
			write(t, root, "a", "reviewed")
			git(t, root, "add", "a")
			write(t, root, "a", "later")
			if name == "unborn nested repository" {
				git(t, root, "init", "-b", "topic", "nested")
			} else {
				write(t, root, ".git/info/attributes", "draft filter=broken\n")
				write(t, root, "draft", "local content")
				git(t, root, "config", "filter.broken.required", "true")
				git(t, root, "config", "filter.broken.clean", "echo invoked >> .git/filter-calls; exit 1")
			}
			status, err := Status(t.Context(), root)
			if err != nil || !slices.Equal(status.Staged, []string{"a"}) || status.Revision == "" || status.IncludeAllError == "" {
				t.Fatalf("staged preview: %+v, %v", status, err)
			}
			req := contracts.GitCommitRequest{Revision: status.Revision, IncludeAll: true, Message: "save"}
			if _, err := Commit(t.Context(), root, req); err == nil || !strings.Contains(err.Error(), "cannot include all") {
				t.Fatalf("all-files selection must explain the failure: %v", err)
			}
			var calls []byte
			if name == "required clean filter" {
				calls = readGitFile(t, root, ".git/filter-calls")
			}
			req.IncludeAll = false
			if _, err := Commit(t.Context(), root, req); err != nil {
				t.Fatal(err)
			}
			if git(t, root, "ls-tree", "--name-only", "HEAD") != "a" || git(t, root, "show", "HEAD:a") != "reviewed" ||
				string(readGitFile(t, root, "a")) != "later" {
				t.Fatal("staged-only commit changed or included working files")
			}
			if calls != nil && !bytes.Equal(calls, readGitFile(t, root, ".git/filter-calls")) {
				t.Fatal("staged-only validation executed a clean filter")
			}
		})
	}
}

func TestPreviewQuarantinesObjectsAndHooksUntilPublication(t *testing.T) {
	ctx := t.Context()
	root := testRepository(t)
	git(t, root, "config", "core.bigFileThreshold", "32")
	hooks := filepath.Join(root, ".git", "private-hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	git(t, root, "config", "core.hooksPath", ".git/private-hooks")
	for _, name := range []string{"post-index-change", "pre-commit", "reference-transaction"} {
		hook := "#!/bin/sh\necho " + name + " >> .git/events\n"
		if err := os.WriteFile(filepath.Join(hooks, name), []byte(hook), 0700); err != nil {
			t.Fatal(err)
		}
	}
	git(t, root, "config", "hook.audit.event", "post-index-change")
	git(t, root, "config", "hook.audit.command", "echo configured >> .git/events")
	text := strings.Repeat("approved ", 256)
	write(t, root, "draft", text)
	blob := git(t, root, "hash-object", "draft")
	preview, err := Status(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	err = withCommitIndex(ctx, root, true, func(index commitIndex) error {
		status, frozen, err := index.freeze(ctx, true)
		if err != nil {
			return err
		}
		if status.Revision != preview.Revision || frozen.tree == "" || frozen.head != "" {
			t.Fatalf("unborn tree differs from preview: %+v %+v", status, frozen)
		}
		if _, err := Output(ctx, root, "cat-file", "-e", blob); err == nil {
			t.Fatal("unpublished blob in real object store")
		}
		unused, err := index.git(ctx, "unrelated", "hash-object", "-w", "--stdin")
		if err != nil {
			return err
		}
		write(t, root, "draft", "saved after freeze")
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if err := index.publishObjects(canceled, frozen); !errors.Is(err, context.Canceled) || index.objects == "" || index.alternate == "" {
			t.Fatalf("canceled publication lost quarantine: %v", err)
		}
		if _, err := Output(ctx, root, "cat-file", "-e", blob); err == nil {
			t.Fatal("canceled publication exposed the frozen blob")
		}
		if err := index.publishObjects(ctx, frozen); err != nil {
			return err
		}
		if index.objects != "" || index.alternate != "" || git(t, root, "show", frozen.tree+":draft") != text {
			t.Fatal("published tree or object store binding is wrong")
		}
		if _, err := index.git(ctx, "", "cat-file", "-e", unused); err == nil {
			t.Fatal("unreachable quarantined object leaked")
		}
		if _, err := os.Stat(filepath.Join(root, ".git/events")); !os.IsNotExist(err) {
			t.Fatal("a preview or validation command ran Git hooks")
		}
		if _, err := index.git(ctx, "", "hook", "run", "pre-commit"); err != nil {
			return err
		}
		cmd := index.command(ctx, "update-ref", "--stdin")
		cmd.Stdin = strings.NewReader("create refs/preview/test " + frozen.tree + "\n")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("update-ref: %v, %s", err, out)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	events := string(readGitFile(t, root, ".git/events"))
	if !strings.Contains(events, "pre-commit") || !strings.Contains(events, "reference-transaction") {
		t.Fatalf("lost configured Git hooks: %q", events)
	}
}
