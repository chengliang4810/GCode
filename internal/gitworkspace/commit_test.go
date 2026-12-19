package gitworkspace

import (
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
