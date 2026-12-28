package host

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/model"
)

func TestCheckoutConfirmationBeforeConversationCreation(t *testing.T) {
	ctx := t.Context()
	dir := temporaryGitRepository(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		goalResponse(w, model.Chat, "Completed.", nil, true)
	}))
	defer server.Close()
	core := modelCheckCore(t, model.Chat, server.URL)
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: dir}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	prepare := func(branch string) *gitworkspace.Checkout {
		t.Helper()
		plan := contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent, Branch: branch}
		checkout, err := gitworkspace.PrepareCheckout(ctx, contracts.GeneralSettings{}, project, plan, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return checkout
	}
	pinned, follow := prepare("main"), prepare("")
	runGitTest(t, dir, "switch", "-c", "outside")
	send := contracts.SendMessage{ProjectID: project.ID, ModelID: "checks/unselected", Text: "Inspect"}
	if err := core.sendMessage(ctx, send, pinned, nil); err == nil {
		t.Fatal("accepted an explicit checkout after a branch switch at the same SHA")
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 0 || len(state.Runs) != 0 || calls.Load() != 0 {
		t.Fatalf("rejected checkout created a session or started a task: %v", err)
	}
	if err := core.sendMessage(ctx, send, follow, nil); err != nil {
		t.Fatal(err)
	}
	state, err = core.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("missing conversation: %v", err)
	}
	state = waitIdle(t, core, state.Sessions[0].ID)
	s := state.Sessions[0]
	if calls.Load() != 1 || s.Branch != "outside" || s.SourceContext == nil || s.SourceContext.Branch != s.Branch ||
		state.Projects[0].Branch != s.Branch || state.Projects[0].Worktrees[0].Branch != s.Branch {
		t.Fatalf("inconsistent checkout after host admission: %+v %+v", s.SourceContext, state.Projects[0])
	}
}

func TestSessionWorktreeReplacementBlocksGitAndManualCompaction(t *testing.T) {
	ctx := t.Context()
	repo := temporaryGitRepository(t)
	runGitTest(t, repo, "config", "user.name", "Test")
	runGitTest(t, repo, "config", "user.email", "test@example.invalid")
	runGitTest(t, repo, "config", "commit.gpgsign", "false")
	tree := filepath.Join(t.TempDir(), "linked")
	runGitTest(t, repo, "worktree", "add", "-b", "topic", tree)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		goalResponse(w, model.Chat, "Completed.", nil, true)
	}))
	defer server.Close()
	core := modelCheckCore(t, model.Chat, server.URL)
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: repo}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	if err := core.SendMessage(ctx, contracts.SendMessage{
		ProjectID: project.ID, ModelID: "checks/unselected", Text: "Initial task",
		Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutReuse, Path: tree, Branch: "topic"},
	}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("missing conversation: %v", err)
	}
	before := waitIdle(t, core, state.Sessions[0].ID)
	s := before.Sessions[0]
	scope := contracts.GitHistoryRequest{SessionID: s.ID, ProjectID: project.ID}
	runGitTest(t, tree, "switch", "-c", "changed")
	if status, err := core.GitStatus(ctx, scope); err != nil || status.Branch != "changed" {
		t.Fatalf("ordinary branch switch rejected: %+v %v", status, err)
	}
	if result, err := core.ListGitHistory(ctx, scope); err != nil || len(result.Commits) != 1 {
		t.Fatalf("history after branch switch: %+v %v", result, err)
	}
	runGitTest(t, repo, "worktree", "remove", tree)
	runGitTest(t, repo, "worktree", "add", tree, "changed")
	head := runGitTest(t, tree, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(tree, "draft"), []byte("other registration"), 0600); err != nil {
		t.Fatal(err)
	}
	// Even a valid revision obtained from the new tree must not authorize
	// the original conversation to commit there.
	status, err := gitworkspace.Status(ctx, tree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.ListGitHistory(ctx, scope); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Errorf("history of replacement: %v", err)
	}
	if _, err := core.GitStatus(ctx, scope); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Errorf("status of replacement: %v", err)
	}
	result, err := core.CommitGit(ctx, contracts.GitCommitRequest{
		Scope: scope, Revision: status.Revision, IncludeAll: true, Message: "must not commit",
	})
	if !errors.Is(err, gitworkspace.ErrWorktreeChanged) || result.SHA != "" || runGitTest(t, tree, "rev-parse", "HEAD") != head {
		t.Errorf("committed to replacement: %+v %v", result, err)
	}
	if err := core.SendMessage(ctx, contracts.SendMessage{SessionID: s.ID, Text: "/compact"}); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Errorf("manual compaction accepted: %v", err)
	}
	if _, _, err := core.compactHookResources(ctx, s, core.storage.ConfigDirectory(), nil); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Errorf("compact worker loaded replacement resources: %v", err)
	}
	after := waitIdle(t, core, s.ID)
	if len(after.Runs) != len(before.Runs) || calls.Load() != 1 || after.Sessions[0].WorktreeID != s.WorktreeID {
		t.Fatalf("replacement ran or changed the binding: runs=%d calls=%d", len(after.Runs), calls.Load())
	}
}

func TestWorktreeProjectRefreshDoesNotRebindExistingSession(t *testing.T) {
	ctx := t.Context()
	repo := temporaryGitRepository(t)
	tree := filepath.Join(t.TempDir(), "project")
	runGitTest(t, repo, "worktree", "add", "-b", "topic", tree)
	core := openRetentionHost(t, t.TempDir())
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: tree}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: project.ID}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("session: %v", err)
	}
	s := state.Sessions[0]
	scope := contracts.GitHistoryRequest{SessionID: s.ID, ProjectID: project.ID}
	original, err := core.GitStatus(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	runGitTest(t, repo, "worktree", "remove", tree)
	runGitTest(t, repo, "worktree", "add", tree, "topic")
	current, err := gitworkspace.Status(ctx, tree)
	if err != nil || current.Revision == original.Revision {
		t.Fatalf("identical content after re-registration shared the old revision: %v", err)
	}
	if _, err := core.GitStatus(ctx, contracts.GitHistoryRequest{ProjectID: project.ID}); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Errorf("stale project accepted replacement: %v", err)
	}
	refs := contracts.RepoRefScope{ProjectID: project.ID, TargetID: "local", RepoPath: tree}
	if err := core.ChangeGitRef(ctx, contracts.ChangeGitRef{Action: contracts.GitListRefs, Scope: refs}); err != nil {
		t.Fatal(err)
	}
	state = waitGitRefs(t, core, refs)
	if gitworkspace.ProjectBinding(state.Projects[0]).ID != gitworkspace.WorktreeID(tree) {
		t.Fatal("project did not observe the new registration")
	}
	if _, err := core.GitStatus(ctx, scope); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Errorf("project refresh rebound an old session: %v", err)
	}
	if _, err := gitworkspace.PrepareWorkspace(ctx, state.Sessions[0], state.Projects[0], true); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Errorf("project-root checkout bypassed task preparation: %v", err)
	}
}

func TestSessionWorktreeSubdirectoryChangesRepositoryBeforeToolLoad(t *testing.T) {
	ctx := t.Context()
	root := temporaryGitRepository(t)
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	core := openRetentionHost(t, t.TempDir())
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: sub}}); err != nil {
		t.Fatal(err)
	}
	project := waitForProjectFiles(t, core).Projects[0]
	if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: project.ID}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("session: %v", err)
	}
	session, err := gitworkspace.PrepareWorkspace(ctx, state.Sessions[0], project, false)
	if err != nil || gitworkspace.SessionBinding(session).ID != gitworkspace.WorktreeID(root) {
		t.Fatalf("missing parent checkout: %+v %v", session.SourceContext, err)
	}
	// The parent registration still exists, but Git in the session directory
	// now uses a different checkout.
	runGitTest(t, sub, "init", "-b", "nested")
	if _, _, err := core.compactHookResources(ctx, session, core.storage.ConfigDirectory(), nil); !errors.Is(err, gitworkspace.ErrWorktreeChanged) {
		t.Fatalf("loaded tools for nested replacement: %v", err)
	}
}
