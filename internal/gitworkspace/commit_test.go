package gitworkspace

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	value, err := Output(t.Context(), dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func testRepository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-b", "main")
	git(t, dir, "config", "user.name", "GCode Test")
	git(t, dir, "config", "user.email", "test@example.invalid")
	git(t, dir, "config", "commit.gpgsign", "false")
	return dir
}

func write(t *testing.T, dir, path, value string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, path), []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCommitStagedThenAll(t *testing.T) {
	dir := testRepository(t)
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "other.git"))
	write(t, dir, "tracked", "first")
	git(t, dir, "add", "tracked")
	write(t, dir, "tracked", "second")
	write(t, dir, "用户 a.txt", "用户")
	write(t, dir, " --option.txt", "option")
	write(t, dir, "-hook", "no-option")
	status, err := Status(t.Context(), dir)
	if err != nil || status.Branch != "main" || !slices.Equal(status.Staged, []string{"tracked"}) || len(status.Unstaged) != 4 {
		t.Fatalf("initial status = %+v, %v", status, err)
	}
	first := contracts.GitCommitRequest{Revision: status.Revision, Message: "First\n\nDetail"}
	result, err := Commit(t.Context(), dir, first)
	if err != nil || result.SHA == "" {
		t.Fatalf("initial commit: %+v, %v", result, err)
	}
	if got := git(t, dir, "show", "HEAD:tracked"); got != "first" {
		t.Fatalf("unstaged content leaked: %q", got)
	}
	if got := git(t, dir, "log", "-1", "--format=%B"); got != first.Message {
		t.Fatalf("message = %q", got)
	}
	if _, err := Commit(t.Context(), dir, first); err == nil {
		t.Fatal("accepted stale request")
	}
	status, err = Status(t.Context(), dir)
	if err != nil || len(status.Staged) != 0 || len(status.Unstaged) != 4 {
		t.Fatalf("second status = %+v, %v", status, err)
	}
	if _, err = Commit(t.Context(), dir, contracts.GitCommitRequest{Revision: status.Revision, Message: "--no-verify", IncludeAll: true}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, dir, "show", "HEAD:tracked"); got != "second" {
		t.Fatalf("did not include tracked file %q", got)
	}
	if got := git(t, dir, "status", "--porcelain"); got != "" {
		t.Fatalf("unclean %q", got)
	}
	if got := git(t, dir, "ls-files"); !strings.Contains(got, "用户 a.txt") {
		t.Fatalf("new filename lost: %q", got)
	}
}

func TestRejectStaleOrEmptyGitCommit(t *testing.T) {
	dir := testRepository(t)
	write(t, dir, "a", "1")
	git(t, dir, "add", "a")
	git(t, dir, "commit", "-m", "initial")
	write(t, dir, "b", "before")
	status, err := Status(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "b", "after")
	stale := contracts.GitCommitRequest{Revision: status.Revision, Message: "no", IncludeAll: true}
	if _, err = Commit(t.Context(), dir, stale); err == nil {
		t.Fatal("accepted changed file")
	}
	status, err = Status(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	stale.Revision = status.Revision
	stale.IncludeAll = false
	if _, err = Commit(t.Context(), dir, stale); err == nil {
		t.Fatal("accepted no staged changes")
	}
	stale.IncludeAll = true
	stale.Message = " "
	if _, err = Commit(t.Context(), dir, stale); err == nil {
		t.Fatal("accepted empty message")
	}
	if got := git(t, dir, "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatal("unexpected commit")
	}
	if got := git(t, dir, "diff", "--cached", "--stat"); got != "" {
		t.Fatal("changed index")
	}
}

func TestCommitAllPreservesIndexAfterFailure(t *testing.T) {
	root := testRepository(t)
	write(t, root, "a", "original")
	status, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	request := contracts.GitCommitRequest{Revision: status.Revision, IncludeAll: true, Message: "Base"}
	if _, err = Commit(t.Context(), root, request); err != nil {
		t.Fatal(err)
	}
	write(t, root, "a", "staged")
	git(t, root, "add", "a")
	write(t, root, "a", "unstaged")
	write(t, root, "b", "untracked")
	status, err = Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	request.Revision = status.Revision
	git(t, root, "config", "user.name", "")
	if _, err = Commit(t.Context(), root, request); err == nil {
		t.Fatal("committed without author")
	}
	if got := git(t, root, "show", ":a"); got != "staged" {
		t.Fatalf("overwrote staged file: %q", got)
	}
	if got := git(t, root, "status", "--porcelain=v1"); got != "MM a\n?? b" {
		t.Fatalf("index changed on failure: %q", got)
	}
	if got := git(t, root, "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatalf("unexpected commit count: %q", got)
	}
	git(t, root, "config", "user.name", "Test")
	lock := filepath.Join(root, ".git", "index.lock")
	if err := os.WriteFile(lock, []byte("reserved"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Commit(t.Context(), root, request); err == nil {
		t.Fatal("ignored another process's lock")
	}
	if got, err := os.ReadFile(lock); err != nil || string(got) != "reserved" {
		t.Fatalf("index lock changed: %q %v", got, err)
	}
}

func TestCommitAllRejectsSameSizeAndTimestamp(t *testing.T) {
	root := testRepository(t)
	git(t, root, "commit", "--allow-empty", "-m", "initial")
	write(t, root, "a", "staged")
	git(t, root, "add", "a")
	write(t, root, "b", "before")
	path := filepath.Join(root, "b")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	head := git(t, root, "rev-parse", "HEAD")
	index := readGitFile(t, root, ".git/index")
	status, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "b", "edited")
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	request := contracts.GitCommitRequest{Revision: status.Revision, IncludeAll: true, Message: "save"}
	if _, err := Commit(t.Context(), root, request); err == nil || !strings.Contains(err.Error(), "refresh") {
		t.Fatalf("accepted stale file or failed for the wrong reason: %v", err)
	}
	if git(t, root, "rev-parse", "HEAD") != head || !bytes.Equal(index, readGitFile(t, root, ".git/index")) {
		t.Fatal("stale commit changed HEAD or the user index")
	}
	refreshed, err := Status(t.Context(), root)
	if err != nil || refreshed.Revision == status.Revision {
		t.Fatalf("unchanged revision: %+v, %v", refreshed, err)
	}
	request.Revision = refreshed.Revision
	if _, err := Commit(t.Context(), root, request); err != nil {
		t.Fatal(err)
	}
	if git(t, root, "show", "HEAD:b") != "edited" || git(t, root, "show", "HEAD:a") != "staged" {
		t.Fatal("commit did not contain the refreshed selection")
	}
}

func readGitFile(t *testing.T, root, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCommitAllSaveDuringAdd(t *testing.T) {
	root := testRepository(t)
	write(t, root, ".gitattributes", "first filter=save\n")
	git(t, root, "add", ".gitattributes")
	git(t, root, "commit", "-m", "initial")
	write(t, root, "a", "staged")
	git(t, root, "add", "a")
	write(t, root, "first", "trigger")
	write(t, root, "last", "old")
	// Git invokes the first file's clean filter after enumerating the paths
	// and before reading the last untracked file.
	git(t, root, "config", "filter.save.clean", "if test -f .git/save; then printf 'longer new bytes' > last; fi; cat")
	git(t, root, "config", "filter.save.required", "true")
	status, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, ".git/save", "armed")
	head := git(t, root, "rev-parse", "HEAD")
	index := readGitFile(t, root, ".git/index")
	result, err := Commit(t.Context(), root, contracts.GitCommitRequest{Revision: status.Revision, IncludeAll: true, Message: "save"})
	if got := string(readGitFile(t, root, "last")); got != "longer new bytes" {
		t.Fatalf("concurrent save did not occur: %q, %v", got, err)
	}
	if err != nil {
		if git(t, root, "rev-parse", "HEAD") != head || !bytes.Equal(index, readGitFile(t, root, ".git/index")) {
			t.Fatal("rejected save changed HEAD or index")
		}
		return
	}
	if got := git(t, root, "show", result.SHA+":last"); got != "old" {
		t.Fatalf("unreviewed bytes reached the commit: %q", got)
	}
}

func TestCommitStagedIsolatesConcurrentAddAndPreservesHooks(t *testing.T) {
	root := testRepository(t)
	write(t, root, "a", "selected")
	git(t, root, "add", "a")
	write(t, root, "a", "later")
	write(t, root, "extra", "other")
	if err := os.Mkdir(filepath.Join(root, ".git", "custom-hooks"), 0700); err != nil {
		t.Fatal(err)
	}
	git(t, root, "config", "core.hooksPath", ".git/custom-hooks")
	hook := `#!/bin/sh
set -eu
test "$(git show :a)" = selected
test -f .git/index.lock
unset GIT_INDEX_FILE
if git add -- extra; then exit 1; fi
printf blocked > .git/add-result
`
	if err := os.WriteFile(filepath.Join(root, ".git/custom-hooks/pre-commit"), []byte(hook), 0700); err != nil {
		t.Fatal(err)
	}
	status, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	index := readGitFile(t, root, ".git/index")
	result, err := Commit(t.Context(), root, contracts.GitCommitRequest{Revision: status.Revision, Message: "staged"})
	if err != nil {
		t.Fatal(err)
	}
	if string(readGitFile(t, root, ".git/add-result")) != "blocked" {
		t.Fatal("concurrent staging was not excluded")
	}
	if !bytes.Equal(index, readGitFile(t, root, ".git/index")) {
		t.Fatal("staged-only commit rewrote the user index")
	}
	git(t, root, "add", "extra")
	if git(t, root, "ls-tree", "--name-only", result.SHA) != "a" || git(t, root, "show", result.SHA+":a") != "selected" ||
		git(t, root, "diff", "--cached", "--name-only") != "extra" || string(readGitFile(t, root, "a")) != "later" {
		t.Fatal("staged, unstaged or concurrent content was lost")
	}
}

func TestCommitStagedRejectsNewStagingBeforeLock(t *testing.T) {
	root := testRepository(t)
	git(t, root, "commit", "--allow-empty", "-m", "initial")
	head := git(t, root, "rev-parse", "HEAD")
	write(t, root, "a", "reviewed")
	git(t, root, "add", "a")
	status, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "extra", "concurrent")
	git(t, root, "add", "extra")
	index := readGitFile(t, root, ".git/index")
	if _, err := Commit(t.Context(), root, contracts.GitCommitRequest{Revision: status.Revision, Message: "save"}); err == nil ||
		!strings.Contains(err.Error(), "refresh") || git(t, root, "rev-parse", "HEAD") != head ||
		!bytes.Equal(index, readGitFile(t, root, ".git/index")) || git(t, root, "show", ":extra") != "concurrent" {
		t.Fatalf("stale staged-only commit lost the concurrent selection: %v", err)
	}
}

func TestCommitPreviewAndHookRejectionPreserveUserIndex(t *testing.T) {
	root := testRepository(t)
	git(t, root, "commit", "--allow-empty", "-m", "initial")
	git(t, root, "config", "core.hooksPath", ".git/hooks")
	head := git(t, root, "rev-parse", "HEAD")
	write(t, root, "a", "staged")
	git(t, root, "add", "a")
	write(t, root, "a", "unstaged")
	write(t, root, "draft", "private draft")
	index := readGitFile(t, root, ".git/index")
	blob := git(t, root, "hash-object", "draft")
	hook := `#!/bin/sh
set -eu
printf changed > a
git add a
echo rejected-by-hook >&2
exit 1
`
	if err := os.WriteFile(filepath.Join(root, ".git/hooks/pre-commit"), []byte(hook), 0700); err != nil {
		t.Fatal(err)
	}
	status, err := Status(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Output(t.Context(), root, "cat-file", "-e", blob); err == nil {
		t.Fatal("preview recorded an untracked blob in the actual object store")
	}
	if !bytes.Equal(index, readGitFile(t, root, ".git/index")) {
		t.Fatal("preview changed the user index")
	}
	_, err = Commit(t.Context(), root, contracts.GitCommitRequest{Revision: status.Revision, IncludeAll: true, Message: "veto"})
	if err == nil || !strings.Contains(err.Error(), "rejected-by-hook") {
		t.Fatalf("hook rejection was ignored: %v", err)
	}
	if git(t, root, "rev-parse", "HEAD") != head || !bytes.Equal(index, readGitFile(t, root, ".git/index")) ||
		string(readGitFile(t, root, "a")) != "changed" {
		t.Fatal("hook rejection changed HEAD or user index, or lost the hook's worktree edit")
	}
	if _, err := os.Stat(filepath.Join(root, ".git/index.lock")); !os.IsNotExist(err) {
		t.Fatalf("index lock not released: %v", err)
	}
}

func TestCommitPatchForChat(t *testing.T) {
	dir := testRepository(t)
	write(t, dir, "file.txt", "before\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "first")
	for _, want := range []string{"+before", "-before\n+after"} {
		sha := git(t, dir, "rev-parse", "HEAD")
		patch, err := CommitPatch(t.Context(), dir, sha)
		if err != nil || !strings.Contains(patch, want) {
			t.Fatalf("%q: %s %v", want, patch, err)
		}
		if want == "+before" {
			write(t, dir, "file.txt", "after\n")
			git(t, dir, "commit", "-am", "second")
		}
	}
	for _, id := range []string{"HEAD", "--help", "HEAD:file.txt", strings.Repeat("x", 40)} {
		if _, err := CommitPatch(t.Context(), dir, id); err == nil {
			t.Fatalf("accepted %q", id)
		}
	}
}
