package host

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/gitworkspace"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestGitHistoryReadsCurrentCheckout(t *testing.T) {
	dir := t.TempDir()
	runGitTest(t, dir, "init", "-b", "main")
	runGitTest(t, dir, "config", "user.name", "历史作者")
	runGitTest(t, dir, "config", "user.email", "history@example.test")
	runGitTest(t, dir, "config", "commit.gpgsign", "false")
	result, err := gitworkspace.History(t.Context(), dir)
	if err != nil || !result.Repository || len(result.Commits) != 0 {
		t.Fatalf("empty repo: %+v %v", result, err)
	}
	runGitTest(t, dir, "commit", "--allow-empty", "-m", "第一个提交")
	runGitTest(t, dir, "switch", "-c", "feature")
	runGitTest(t, dir, "commit", "--allow-empty", "-m", "feature work")
	runGitTest(t, dir, "switch", "main")
	runGitTest(t, dir, "merge", "--no-ff", "feature", "-m", "merge feature")
	sub := filepath.Join(dir, "subdir")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	core := openRetentionHost(t, t.TempDir())
	core.mu.Lock()
	session := newTestSession(t, core, "", "History")
	core.state.Sessions[core.state.SessionIndex(session.ID)].CWD = sub
	core.mu.Unlock()
	result, err = core.ListGitHistory(t.Context(), contracts.GitHistoryRequest{SessionID: session.ID})
	if err != nil || len(result.Commits) != 3 || !gitworkspace.SamePath(result.Root, dir) || result.Commits[0].Subject != "merge feature" || len(result.Commits[0].Parents) != 2 || result.Commits[0].Author != "历史作者" || len(result.Commits[0].Refs) == 0 || result.Commits[0].AuthoredAt.IsZero() {
		t.Fatalf("history: %+v %v", result, err)
	}
	if _, err := core.ListGitHistory(t.Context(), contracts.GitHistoryRequest{SessionID: "missing"}); err == nil {
		t.Fatal("unknown session accepted")
	}
	result, err = gitworkspace.History(t.Context(), t.TempDir())
	if err != nil || result.Repository {
		t.Fatalf("non-repo: %+v %v", result, err)
	}
}

func TestGitHistoryRejectsMovedProjectRegardlessOfPath(t *testing.T) {
	for _, name := range []string{"missing", "not a git repository"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			core := openRetentionHost(t, t.TempDir())
			if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: path}}); err != nil {
				t.Fatal(err)
			}
			scope := contracts.GitHistoryRequest{ProjectID: waitForProjectFiles(t, core).Projects[0].ID}
			result, err := core.ListGitHistory(t.Context(), scope)
			if err != nil || result.Repository {
				t.Fatalf("plain project: %+v %v", result, err)
			}
			if err := os.Rename(path, path+"-moved"); err != nil {
				t.Fatal(err)
			}
			if _, err := core.ListGitHistory(t.Context(), scope); err == nil {
				t.Fatal("missing project reported as a non-repository")
			}
		})
	}
}

func TestGitHistoryBoundsAndCancellation(t *testing.T) {
	dir := t.TempDir()
	runGitTest(t, dir, "init", "-b", "main")
	var input strings.Builder
	for i := 0; i < 501; i++ {
		message := fmt.Sprintf("commit %d", i)
		fmt.Fprintf(&input, "commit refs/heads/main\ncommitter Test <history@example.test> %d +0000\ndata %d\n%s\n\n", 1700000000+i, len(message), message)
	}
	command := exec.Command("git", "-C", dir, "fast-import", "--quiet")
	command.Stdin = strings.NewReader(input.String())
	if data, err := command.CombinedOutput(); err != nil {
		t.Fatalf("fast import: %v %s", err, data)
	}
	result, err := gitworkspace.History(t.Context(), dir)
	if err != nil || !result.Truncated || len(result.Commits) != 500 || result.Commits[0].Subject != "commit 500" {
		t.Fatalf("bounded history: count=%d truncated=%t error=%v", len(result.Commits), result.Truncated, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := gitworkspace.History(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}
