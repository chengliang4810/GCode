package host

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/model"
)

func TestPlainInputDefersWorkspaceCheckToRun(t *testing.T) {
	core, _ := resourceCore(t)
	core.mu.Lock()
	defer core.mu.Unlock()
	session := contracts.Session{ID: "id", CWD: t.TempDir(), WorktreeID: "replaced"}
	for _, text := range []string{"plain", "See [docs](https://example.org/a) or src/main.go"} {
		if cwd, err := core.sessionPromptDirectoryLocked(session, text); err != nil || cwd != session.CWD {
			t.Fatalf("plain input performed a workspace probe: cwd=%q err=%v", cwd, err)
		}
	}
	for _, text := range []string{
		"/review task",
		contracts.PromptReference{Kind: "command", ID: "review", Label: "Review"}.Markdown(),
		"Use " + contracts.PromptReference{Kind: "skill", ID: "docs", Label: "Docs"}.Markdown(),
		"Ask " + contracts.PromptReference{Kind: "mcp", ID: "tools", Label: "Tools"}.Markdown(),
	} {
		if _, err := core.sessionPromptDirectoryLocked(session, text); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
			t.Fatalf("expanded input did not validate its workspace: %q: %v", text, err)
		}
	}
	if _, err := core.prepareSessionWorkspaceLocked(t.Context(), session, true); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Fatalf("run preparation accepted a replaced workspace: %v", err)
	}
}

func TestRemovedWorktreeReturnsOnNextTask(t *testing.T) {
	repository := temporaryGitRepository(t)
	var requests atomic.Int32
	var verify atomic.Bool
	var verifyShell atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if verify.Load() {
			var body struct {
				Messages []struct{ Role, Content string }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			cwd := "- Primary working directory: " + filepath.ToSlash(repository) + "\n- Is a Git repository: true"
			if len(body.Messages) == 0 || body.Messages[0].Role != "system" || strings.Count(body.Messages[0].Content, "# Environment") != 1 || !strings.Contains(body.Messages[0].Content, cwd) {
				t.Errorf("model request must name the restored working directory once: %s", cwd)
			}
			verify.Store(false)
			verifyShell.Store(true)
			goalResponse(w, model.Chat, "", &model.Call{
				ID: "write-returned", Name: "write", Arguments: `{"path":"returned.txt","content":"main workspace"}`,
			}, false)
			return
		}
		if verifyShell.Swap(false) {
			goalResponse(w, model.Chat, "", &model.Call{
				ID: "copy-returned", Name: "shell",
				Arguments: `{"command":"cp returned.txt shell-workspace.txt","description":"Copy the restored workspace file"}`,
			}, false)
			return
		}
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	t.Cleanup(server.Close)
	core := modelCheckCore(t, model.Chat, server.URL)
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: repository}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	if err := core.SendMessage(t.Context(), contracts.SendMessage{
		ProjectID: project.ID, ModelID: "checks/unselected", Text: "Original task", Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "main"},
	}); err != nil {
		t.Fatal(err)
	}
	summary, _ := core.Snapshot(t.Context())
	original := waitIdle(t, core, summary.Sessions[0].ID).Sessions[0]
	// A second conversation sharing the checkout must retain its own historical binding.
	core.mu.Lock()
	other := newTestSession(t, core, project.ID, "Other conversation")
	other.CWD, other.Branch, other.WorktreeID, other.SourceContext = original.CWD, original.Branch, original.WorktreeID, original.SourceContext
	core.state.Sessions[core.state.SessionIndex(other.ID)] = other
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
	if err := core.ChangeGitRef(t.Context(), contracts.ChangeGitRef{Action: contracts.GitListRefs, Scope: scope}); err != nil {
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
		indexPath := filepath.Join(core.storage.ConfigDirectory(), "index.json")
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
		err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: original.ID, Text: "Rejected task"})
		if err == nil {
			t.Fatal("task accepted despite persistence failure")
		}
		core.mu.Lock()
		current := core.state.Sessions[core.state.SessionIndex(original.ID)]
		active := core.runs[original.ID]
		core.mu.Unlock()
		if current.CWD != original.CWD || current.Branch != original.Branch || active != nil || requests.Load() != beforeRequests {
			t.Fatal("failed acceptance changed workspace or executed a task")
		}
	}()
	runGitTest(t, repository, "switch", "-c", "actual-project-branch")
	verify.Store(true)
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: original.ID, Text: "Next task"}); err != nil {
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
	messages := after.Messages[original.ID]
	if len(messages) < 4 {
		t.Fatal("historical conversation was lost")
	}
	var tools []string
	for _, block := range messages[len(messages)-1].Blocks {
		if tool := block.Tool; tool != nil {
			if tool.IsError || tool.Status != "completed" {
				t.Errorf("%s did not complete: %s", tool.Name, tool.Status)
			}
			tools = append(tools, tool.Name)
		}
	}
	if len(tools) != 2 || tools[0] != "write" || tools[1] != "shell" {
		t.Fatalf("restored workspace tools = %v, want [write shell]", tools)
	}
}

func TestPrepareRunWorkspaceRejectsUnavailableAndReplacedDirectories(t *testing.T) {
	for _, name := range []string{"missing project", "ordinary replacement", "same repository subdirectory", "different repository", "automatic continuation", "missing model", "file replacement"} {
		t.Run(name, func(t *testing.T) {
			repository := temporaryGitRepository(t)
			tree := filepath.Join(t.TempDir(), "checkout")
			if name == "same repository subdirectory" {
				tree = filepath.Join(repository, "checkout")
			}
			runGitTest(t, repository, "worktree", "add", "-b", "topic", tree)
			core := modelCheckCore(t, model.Chat, "http://unused.invalid")
			core.mu.Lock()
			project := contracts.Project{ID: "project", Path: repository}
			core.state.Projects = append(core.state.Projects, project)
			session := newTestSession(t, core, project.ID, "Original")
			session.CWD, session.Branch, session.WorktreeID = tree, "topic", gitworkspace.WorktreeID(tree)
			core.state.Sessions[core.state.SessionIndex(session.ID)] = session
			run := testExecution(t)
			run.ID = "test"
			core.runs[session.ID] = run
			core.mu.Unlock()
			runGitTest(t, repository, "worktree", "remove", tree)
			switch name {
			case "missing project":
				project.Path = filepath.Join(t.TempDir(), "missing")
			case "ordinary replacement", "same repository subdirectory":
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
				err := core.SendMessage(context.Background(), contracts.SendMessage{SessionID: session.ID, Text: "Try", ModelID: "missing/model"})
				if err == nil {
					t.Fatal("invalid model accepted")
				}
			}
			if name != "missing model" {
				_, err := gitworkspace.PrepareWorkspace(t.Context(), session, project, name != "automatic continuation")
				if err == nil {
					t.Fatal("unavailable/replaced workspace accepted")
				}
			}
			core.mu.Lock()
			current := core.state.Sessions[core.state.SessionIndex(session.ID)]
			delete(core.runs, session.ID)
			core.mu.Unlock()
			if current.CWD != session.CWD || current.Branch != session.Branch || current.WorktreeID != session.WorktreeID {
				t.Fatal("rejected preparation changed historical binding")
			}
		})
	}
}

func TestSessionWorktreeIdentityAcrossBranchSwitchAndReplacement(t *testing.T) {
	ctx := t.Context()
	repo := temporaryGitRepository(t)
	tree := filepath.Join(t.TempDir(), "linked")
	runGitTest(t, repo, "worktree", "add", "-b", "topic", tree)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	defer server.Close()
	core := modelCheckCore(t, model.Chat, server.URL)
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: repo}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	if err := core.SendMessage(ctx, contracts.SendMessage{
		ProjectID: project.ID, ModelID: "checks/unselected", Text: "Original",
		Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutReuse, Path: tree, Branch: "topic"},
	}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("missing original session: %v", err)
	}
	original := waitIdle(t, core, state.Sessions[0].ID).Sessions[0]
	runGitTest(t, tree, "switch", "-c", "changed")
	if err := core.SendMessage(ctx, contracts.SendMessage{SessionID: original.ID, Text: "Same worktree"}); err != nil {
		t.Fatal(err)
	}
	before := waitIdle(t, core, original.ID)
	session := before.Sessions[0]
	if session.Branch != "changed" || session.WorktreeID != original.WorktreeID || session.SourceContext == nil ||
		session.SourceContext.Branch != session.Branch || session.SourceContext.CheckoutID != session.WorktreeID {
		t.Fatalf("branch switch changed the binding: %+v", session)
	}
	runGitTest(t, repo, "worktree", "remove", tree)
	if _, err := gitworkspace.PrepareWorkspace(ctx, session, project, false); err == nil {
		t.Fatal("moved a removed worktree without permission")
	}
	moved, err := gitworkspace.PrepareWorkspace(ctx, session, project, true)
	if err != nil || moved.WorktreeID != "" || moved.CWD != repo || moved.Branch != "main" {
		t.Fatalf("removed worktree was not rebound to the project: %+v, %v", moved, err)
	}
	runGitTest(t, repo, "worktree", "add", tree, "changed")
	if gitworkspace.WorktreeID(tree) == session.WorktreeID {
		stamp := time.Now().Add(-time.Minute)
		if err := os.Chtimes(filepath.Join(tree, ".git"), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for _, allowMove := range []bool{false, true} {
		if _, err := gitworkspace.PrepareWorkspace(ctx, session, project, allowMove); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
			t.Errorf("replacement with allowMove=%t: %v", allowMove, err)
		}
	}
	if err := core.SendMessage(ctx, contracts.SendMessage{SessionID: session.ID, Text: "Replacement"}); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Fatalf("expected the host to reject the replacement, got %v", err)
	}

	// A worker already accepted before replacement must stop before loading tools.
	run := testExecution(t)
	core.mu.Lock()
	core.runs[session.ID] = run
	core.mu.Unlock()
	worker := turn{session: session, live: sessionModel{core: core, sessionID: session.ID, run: run}}
	err = worker.execute(ctx, nil)
	core.mu.Lock()
	delete(core.runs, session.ID)
	core.mu.Unlock()
	if !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Fatalf("worker did not reject the changed registration: %v", err)
	}
	after, err := core.Snapshot(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	current := after.Sessions[0]
	if len(before.Messages[session.ID]) == 0 || len(after.Messages[session.ID]) != len(before.Messages[session.ID]) {
		t.Fatal("rejected input changed the conversation")
	}
	if len(after.Runs) != len(before.Runs) || requests.Load() != 2 || current.WorktreeID != session.WorktreeID ||
		current.SourceContext == nil || !current.SourceContext.ObservedAt.Equal(session.SourceContext.ObservedAt) {
		t.Fatal("rejected replacement started a run or changed the last observation")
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
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: repository}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	if err := core.SendMessage(t.Context(), contracts.SendMessage{ProjectID: project.ID, ModelID: "checks/unselected", Text: "Running task", Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "main"}}); err != nil {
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
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: original.ID, Text: "Queued next task"}); err != nil {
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
