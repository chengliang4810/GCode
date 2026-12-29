package host

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestCommitGitMatchesActiveWorktree(t *testing.T) {
	for _, tc := range []struct {
		name, active, commit string
		independent          bool
	}{
		{"same directory", "root", "root", false},
		{"session below root", "sub", "root", false},
		{"commit below root", "root", "sub", false},
		{"nested repository", "nested", "root", true},
		{"linked worktree", "linked", "root", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := temporaryGitRepository(t)
			runGitTest(t, root, "config", "user.name", "Test")
			runGitTest(t, root, "config", "user.email", "test@example.invalid")
			runGitTest(t, root, "config", "commit.gpgsign", "false")
			sub := filepath.Join(root, "sub")
			if err := os.Mkdir(sub, 0700); err != nil {
				t.Fatal(err)
			}
			dirs := map[string]string{"root": root, "sub": sub}
			switch tc.active {
			case "nested":
				dirs["nested"] = filepath.Join(root, "nested")
				runGitTest(t, root, "init", "-b", "main", dirs["nested"])
				if err := os.WriteFile(filepath.Join(root, ".git", "info", "exclude"), []byte("/nested/\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "linked":
				dirs["linked"] = filepath.Join(t.TempDir(), "linked")
				runGitTest(t, root, "worktree", "add", "-b", "linked", dirs["linked"])
			}
			if err := os.WriteFile(filepath.Join(sub, "draft"), []byte("reviewed"), 0600); err != nil {
				t.Fatal(err)
			}
			core := openRetentionHost(t, t.TempDir())
			core.mu.Lock()
			core.state.Projects = []contracts.Project{{ID: "run", Path: dirs[tc.active]}, {ID: "commit", Path: dirs[tc.commit]}}
			session := newTestSession(t, core, "run", "Active")
			core.runs[session.ID] = testExecution(t)
			core.mu.Unlock()
			scope := contracts.GitHistoryRequest{ProjectID: "commit"}
			status, err := core.GitStatus(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			head := runGitTest(t, root, "rev-parse", "HEAD")
			result, err := core.CommitGit(t.Context(), contracts.GitCommitRequest{
				Scope: scope, Message: "save", Revision: status.Revision, IncludeAll: true,
			})
			if tc.independent {
				if err != nil || result.SHA == head || runGitTest(t, root, "show", "HEAD:sub/draft") != "reviewed" {
					t.Fatalf("blocked independent commit: %+v, %v", result, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "wait") || runGitTest(t, root, "rev-parse", "HEAD") != head {
				t.Fatalf("commit ignored active session: %+v, %v", result, err)
			}
		})
	}
}

func TestCommitGitExcludesExistingSessionsUntilInstalled(t *testing.T) {
	root := temporaryGitRepository(t)
	runGitTest(t, root, "config", "user.name", "Test")
	runGitTest(t, root, "config", "user.email", "test@example.invalid")
	runGitTest(t, root, "config", "commit.gpgsign", "false")
	runGitTest(t, root, "config", "core.hooksPath", ".git/hooks")
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "draft"), []byte("reviewed"), 0600); err != nil {
		t.Fatal(err)
	}
	hook := `#!/bin/sh
set -eu
test -f .git/index.lock
test "$(git show :sub/draft)" = reviewed
touch .git/paused
for i in 1 2 3 4 5 6 7 8 9 10; do
    test ! -f .git/resume || exit 0
    sleep 1
done
exit 1
`
	if err := os.WriteFile(filepath.Join(root, ".git/hooks/pre-commit"), []byte(hook), 0700); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			goalResponse(w, model.Chat, "", &model.Call{ID: "read-draft", Name: "read", Arguments: `{"path":"draft"}`}, true)
			return
		case 2:
			subagentWireCall(w, model.Chat, "write", `{"path":"draft","content":"from session"}`)
			return
		}
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	defer server.Close()
	core := modelCheckCore(t, model.Chat, server.URL)
	core.mu.Lock()
	core.state.Projects = []contracts.Project{{ID: "root", Path: root}, {ID: "sub", Path: sub}}
	parent := newTestSession(t, core, "root", "Parent")
	child := newTestSession(t, core, "sub", "Child")
	core.mu.Unlock()
	scope := contracts.GitHistoryRequest{ProjectID: "root"}
	status, err := core.GitStatus(t.Context(), scope)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := core.CommitGit(t.Context(), contracts.GitCommitRequest{
			Scope: scope, Revision: status.Revision, Message: "save", IncludeAll: true,
		})
		done <- err
	}()
	resume := func() {
		if err := os.WriteFile(filepath.Join(root, ".git/resume"), nil, 0600); err != nil {
			t.Error(err)
		}
	}
	defer func() {
		if done != nil {
			resume()
			<-done
		}
	}()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(root, ".git/paused")); err == nil {
			break
		}
		select {
		case err := <-done:
			done = nil
			t.Fatalf("commit ended before hook: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for Git pre-commit")
		}
	}
	send := func(session contracts.Session) error {
		return core.SendMessage(t.Context(), contracts.SendMessage{
			SessionID: session.ID, ModelID: "checks/unselected", RequestID: session.ID, Text: "Write draft",
		})
	}
	for _, session := range []contracts.Session{parent, child} {
		if err := send(session); err == nil || !strings.Contains(err.Error(), "wait") {
			t.Fatalf("session in %s accepted during commit or wrong error: %v", session.CWD, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("started a model during a commit")
	}
	if err := os.WriteFile(filepath.Join(sub, "draft"), []byte("external save after approval"), 0600); err != nil {
		t.Fatal(err)
	}
	resume()
	err = <-done
	done = nil
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(sub, "draft")); err != nil || string(data) != "external save after approval" ||
		runGitTest(t, root, "show", "HEAD:sub/draft") != "reviewed" || runGitTest(t, root, "show", ":sub/draft") != "reviewed" {
		t.Fatalf("commit mixed in or discarded an external save: %q, %v", data, err)
	}
	if err := send(child); err != nil {
		t.Fatalf("session still blocked after commit: %v", err)
	}
	waitIdle(t, core, child.ID)
	if data, err := os.ReadFile(filepath.Join(sub, "draft")); err != nil || string(data) != "from session" ||
		runGitTest(t, root, "show", "HEAD:sub/draft") != "reviewed" {
		t.Fatalf("wrong committed or subsequent session content: %q, %v", data, err)
	}
}
