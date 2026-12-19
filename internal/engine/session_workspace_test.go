package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestRemovedWorktreeReturnsOnNextTask(t *testing.T) {
	repository := temporaryGitRepository(t)
	var requests atomic.Int32
	var verify atomic.Bool
	var verifyShell atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if verify.Load() {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			encoded, _ := json.Marshal(body["messages"])
			// EnvironmentInstructions quotes Windows paths; JSON adds another escape layer.
			quoted, _ := json.Marshal(repository)
			environment, _ := json.Marshal("Working directory: " + string(quoted))
			if !strings.Contains(string(encoded), strings.Trim(string(environment), "\"")) {
				t.Errorf("model request lacks new working directory: %s", encoded)
			}
			verify.Store(false)
			verifyShell.Store(true)
			subagentWireCall(w, model.Chat, "write", `{"path":"returned.txt","content":"main workspace"}`)
			return
		}
		if verifyShell.Swap(false) {
			command := `{"command":"cp returned.txt shell-workspace.txt"}`
			if runtime.GOOS == "windows" {
				command = `{"command":"Copy-Item -LiteralPath returned.txt -Destination shell-workspace.txt"}`
			}
			subagentWireCall(w, model.Chat, "shell", command)
			return
		}
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	t.Cleanup(server.Close)
	core := modelCheckCore(t, model.Chat, server.URL)
	if err := core.Execute(t.Context(), contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: repository}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{
		ProjectID: project.ID, ModelID: "checks/unselected", Text: "Original task", Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "main"},
	}}); err != nil {
		t.Fatal(err)
	}
	summary, _ := core.Snapshot(t.Context())
	original := waitIdle(t, core, summary.Sessions[0].ID).Sessions[0]
	// A second conversation sharing the checkout must retain its own historical binding.
	core.mu.Lock()
	other := newTestSession(t, core, project.ID, "Other conversation")
	other.CWD, other.Branch, other.WorktreeID, other.SourceContext = original.CWD, original.Branch, original.WorktreeID, original.SourceContext
	core.state.Sessions[core.sessionIndex(other.ID)] = other
	core.mu.Unlock()
	runGitTest(t, repository, "worktree", "remove", original.CWD)
	runGitTest(t, repository, "branch", "-D", original.Branch)
	// External cleanup can remove Git metadata while retaining generated files.
	if err := os.MkdirAll(filepath.Join(original.CWD, "output"), 0700); err != nil {
		t.Fatal(err)
	}
	residual := filepath.Join(original.CWD, "output", "evidence.txt")
	if err := os.WriteFile(residual, []byte("keep evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	historical, err := core.Snapshot(t.Context(), original.ID)
	if err != nil {
		t.Fatal(err)
	}
	var before contracts.Session
	for _, s := range historical.Sessions {
		if s.ID == original.ID {
			before = s
		}
	}
	if !before.WorktreeMissing || before.CWD != original.CWD || before.Branch != original.Branch {
		t.Fatalf("view rewrote history: %+v", before)
	}
	scope := contracts.RepoRefScope{ProjectID: project.ID, TargetID: "local", RepoPath: repository}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "git.refs.load", Git: &contracts.GitRequest{Scope: scope}}); err != nil {
		t.Fatal(err)
	}
	refreshed := waitGitRefs(t, core, scope)
	for _, s := range refreshed.Sessions {
		if s.ID == original.ID && s.Branch != original.Branch {
			t.Fatal("project refresh overwrote historical branch")
		}
	}
	// Failure to commit task acceptance must not publish a relocated binding.
	func() {
		indexPath := filepath.Join(core.storage.ConfigDirectory(), "engine.json")
		backup := indexPath + ".workspace-test"
		if err := os.Rename(indexPath, backup); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(indexPath, 0700); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.Remove(indexPath); err != nil {
				t.Error(err)
			}
			if err := os.Rename(backup, indexPath); err != nil {
				t.Error(err)
			}
		}()
		beforeRequests := requests.Load()
		err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: original.ID, Text: "Rejected task"}})
		if err == nil {
			t.Fatal("task accepted despite persistence failure")
		}
		core.mu.Lock()
		current := core.state.Sessions[core.sessionIndex(original.ID)]
		active := core.runs[original.ID]
		core.mu.Unlock()
		if current.CWD != original.CWD || current.Branch != original.Branch || active != nil || requests.Load() != beforeRequests {
			t.Fatal("failed acceptance changed workspace or executed a task")
		}
	}()
	runGitTest(t, repository, "switch", "-c", "actual-project-branch")
	verify.Store(true)
	if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: original.ID, Text: "Next task"}}); err != nil {
		t.Fatal(err)
	}
	after := waitIdle(t, core, original.ID)
	for _, s := range after.Sessions {
		if s.ID == original.ID && (s.CWD != repository || s.Branch != "actual-project-branch" || s.WorktreeID != "" || s.WorktreeMissing || s.SourceContext == nil || s.SourceContext.CWD != repository) {
			t.Fatalf("incorrect relocated workspace: %+v", s)
		}
		if s.ID == other.ID && (s.CWD != other.CWD || s.Branch != other.Branch || s.WorktreeID != other.WorktreeID) {
			t.Fatal("another conversation was rebound")
		}
	}
	data, err := os.ReadFile(filepath.Join(repository, "returned.txt"))
	if err != nil || string(data) != "main workspace" {
		t.Fatalf("tool used wrong workspace: %q %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(repository, "shell-workspace.txt")); err != nil || string(data) != "main workspace" {
		t.Fatalf("shell did not use the rebound workspace: %q %v", data, err)
	}
	if content, err := os.ReadFile(residual); err != nil || string(content) != "keep evidence" {
		t.Fatal("residual files were changed")
	}
	if _, err := os.Stat(filepath.Join(original.CWD, ".git")); !os.IsNotExist(err) {
		t.Fatal("removed Git metadata was recreated")
	}
	if len(after.Messages[original.ID]) < 4 {
		t.Fatal("historical conversation was lost")
	}
}

func TestPrepareRunWorkspaceRejectsUnavailableAndReplacedDirectories(t *testing.T) {
	for _, name := range []string{"missing project", "ordinary replacement", "different repository", "automatic continuation", "missing model", "file replacement"} {
		t.Run(name, func(t *testing.T) {
			repository := temporaryGitRepository(t)
			tree := filepath.Join(t.TempDir(), "checkout")
			runGitTest(t, repository, "worktree", "add", "-b", "topic", tree)
			core := modelCheckCore(t, model.Chat, "http://unused.invalid")
			core.mu.Lock()
			project := contracts.Project{ID: "project", Path: repository}
			core.state.Projects = append(core.state.Projects, project)
			session := newTestSession(t, core, project.ID, "Original")
			session.CWD, session.Branch, session.WorktreeID = tree, "topic", worktreeIdentity(tree)
			core.state.Sessions[core.sessionIndex(session.ID)] = session
			run := &activeRun{id: "test", cancel: func() {}}
			core.runs[session.ID] = run
			core.mu.Unlock()
			runGitTest(t, repository, "worktree", "remove", tree)
			switch name {
			case "missing project":
				project.Path = filepath.Join(t.TempDir(), "missing")
			case "ordinary replacement":
				if err := os.Mkdir(tree, 0700); err != nil {
					t.Fatal(err)
				}
			case "file replacement":
				if err := os.WriteFile(tree, []byte("replacement"), 0600); err != nil {
					t.Fatal(err)
				}
			case "different repository":
				runGitTest(t, filepath.Dir(tree), "init", "--initial-branch=other", tree)
			case "missing model":
				core.mu.Lock()
				delete(core.runs, session.ID)
				core.mu.Unlock()
				err := core.Execute(context.Background(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: session.ID, Text: "Try", ModelID: "missing/model"}})
				if err == nil {
					t.Fatal("invalid model accepted")
				}
			}
			if name != "missing model" {
				_, err := prepareSessionWorkspace(t.Context(), session, project, name != "automatic continuation")
				if err == nil {
					t.Fatal("unavailable/replaced workspace accepted")
				}
			}
			core.mu.Lock()
			current := core.state.Sessions[core.sessionIndex(session.ID)]
			delete(core.runs, session.ID)
			core.mu.Unlock()
			if current.CWD != session.CWD || current.Branch != session.Branch || current.WorktreeID != session.WorktreeID {
				t.Fatal("rejected preparation changed historical binding")
			}
		})
	}
}

func TestRemovedWorktreeQueuedTaskWaitsForBoundary(t *testing.T) {
	repository := temporaryGitRepository(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			close(entered)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	t.Cleanup(server.Close)
	core := modelCheckCore(t, model.Chat, server.URL)
	if err := core.Execute(t.Context(), contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: repository}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{ProjectID: project.ID, ModelID: "checks/unselected", Text: "Running task", Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "main"}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("first task did not reach model")
	}
	summary, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	original := summary.Sessions[0]
	if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: original.ID, Text: "Queued next task"}}); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, repository, "worktree", "remove", original.CWD)
	during, err := core.Snapshot(t.Context(), original.ID)
	if err != nil {
		t.Fatal(err)
	}
	if during.Sessions[0].CWD != original.CWD || len(during.Queue) != 1 {
		t.Fatal("queued task changed the running workspace")
	}
	close(release)
	after := waitQueueDone(t, core, original.ID)
	if after.Sessions[0].CWD != repository || after.Sessions[0].Branch != "main" || after.Sessions[0].WorktreeMissing || len(after.Queue) != 0 || len(after.Runs) != 2 {
		t.Fatalf("queued task did not relocate at boundary: %+v", after.Sessions[0])
	}
}
