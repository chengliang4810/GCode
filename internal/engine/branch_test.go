package engine

import (
	"context"
	"gcode/internal/gitworkspace"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestBranchCopiesTranscriptAsTopLevelConversation(t *testing.T) {
	home := t.TempDir()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = core.Close() }()
	ctx := context.Background()
	if err = core.CreateSession(ctx, contracts.CreateSession{Name: "Parent"}); err != nil {
		t.Fatal(err)
	}
	parent := core.state.Sessions[0]
	releaseParentView := pinSessionView(t, core, parent.ID)
	defer releaseParentView()
	parent.Pinned, parent.Archived, parent.Unread, parent.PinOrder = true, true, true, 4
	parent.Goal = &contracts.SessionGoal{ID: "parent-goal", Status: contracts.GoalPaused}
	parent.SubagentType, parent.RunningSubagents, parent.LastOutcome = "Explore", 2, "completed"
	core.state.Sessions[0] = parent
	const todoArgs = `{"plan":[{"step":"Parent task","status":"in_progress"}]}`
	core.journal.Transcripts[parent.ID].History = []model.Message{
		{Role: "user", Text: "parent request", UserInput: true, InputIDs: []string{"parent-input"}},
		{Role: "assistant", Calls: []model.Call{
			{ID: "Parent_Todo", Name: "update_plan", Arguments: todoArgs},
			{ID: "Stable_Call", Name: "read", Arguments: `{"path":"proof.txt"}`},
		}},
		{Role: "tool", CallID: "Parent_Todo", Text: "Parent task"},
		{Role: "tool", CallID: "Stable_Call", Text: "parent proof"},
		{Role: "assistant", Text: "parent answer"},
	}
	core.journal.Transcripts[parent.ID].Context = model.CloneMessages(core.journal.Transcripts[parent.ID].History)
	core.state.Messages[parent.ID] = []contracts.Message{{ID: "parent-display", SessionID: parent.ID, Role: "assistant",
		Blocks: []contracts.Block{
			{ID: "Parent_Todo", Kind: "tool", Tool: &contracts.ToolCall{ID: "Parent_Todo", Name: "update_plan", Kind: contracts.ToolTodo, Status: "completed", Args: todoArgs, Progress: &contracts.PlanProgress{Plan: []contracts.PlanStep{{Text: "Parent task", Status: "in_progress"}}}}},
			{ID: "answer", Kind: "text", Text: "parent answer"},
		}}}
	if err = core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkBranch, SessionID: parent.ID, RequestID: "branch-once", Name: "Parent branch"}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(ctx)
	branch := snapshot.Sessions[0]
	releaseBranchView := pinSessionView(t, core, branch.ID)
	defer releaseBranchView()
	snapshot, err = core.Snapshot(ctx, parent.ID, branch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if branch.ID == parent.ID || branch.ParentSessionID != "" || branch.SideChat || !branch.TopLevel() {
		t.Fatalf("branch is not a conversation of its own: %+v", branch)
	}
	if branch.Title != "Parent branch" || branch.CreationRequestID != "branch-once" {
		t.Fatalf("branch did not keep its creation identity: %+v", branch)
	}
	// A branch is the user's own conversation, so it starts empty of the parent's
	// execution and presentation state while keeping the transcript.
	if branch.Goal != nil || branch.SubagentType != "" || branch.RunningSubagents != 0 || branch.Status != contracts.Idle ||
		branch.Pinned || branch.Archived || branch.Unread || branch.PinOrder != 0 || branch.LastOutcome != "" {
		t.Fatalf("branch inherited parent execution or presentation state: %+v", branch)
	}
	if branch.CWD != parent.CWD || branch.ProjectID != parent.ProjectID || branch.ModelID != parent.ModelID {
		t.Fatalf("branch did not inherit its workspace and model: %+v", branch)
	}
	history := core.journal.Transcripts[branch.ID].History
	if len(history) != 4 || len(history[1].Calls) != 1 || history[1].Calls[0].ID != "Stable_Call" ||
		history[2].CallID != "Stable_Call" || !reflect.DeepEqual(core.journal.Transcripts[branch.ID].Context, history) {
		t.Fatalf("branch model history did not retain just the non-todo exchange: %+v", history)
	}
	if len(core.journal.Transcripts[parent.ID].History) != 5 || len(todoLists(snapshot.Messages[parent.ID])) != 1 {
		t.Fatal("copying the branch changed the parent's todo records")
	}
	messages := snapshot.Messages[branch.ID]
	if len(messages) != len(snapshot.Messages[parent.ID]) || len(messages) == 0 {
		t.Fatalf("branch transcript was not copied: %+v", messages)
	}
	for _, message := range messages {
		if message.SessionID != branch.ID || message.Streaming {
			t.Fatalf("branch reused mutable or streaming message identity: %+v", message)
		}
		if len(message.Blocks) != 1 || message.Blocks[0].ID != "answer" {
			t.Fatalf("branch inherited the parent's checklist or lost its answer: %+v", message.Blocks)
		}
	}
	if err = core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkBranch, SessionID: parent.ID, RequestID: "branch-once"}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ = core.Snapshot(ctx)
	if len(snapshot.Sessions) != 2 {
		t.Fatal("retrying a creation request created another branch")
	}
	if err := core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkSideChat, SessionID: parent.ID, RequestID: "branch-once"}); err == nil {
		t.Fatal("reused a top-level branch request for a side chat")
	}
}

func TestBranchIntoNewWorktreeTakesOwnCheckout(t *testing.T) {
	repository := temporaryGitRepository(t)
	home := t.TempDir()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	ctx := context.Background()
	if err = core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: repository}}); err != nil {
		t.Fatal(err)
	}
	before := waitForProjectFiles(t, core)
	project := before.Projects[0]
	if !project.GitDetected || len(project.Worktrees) != 1 {
		t.Fatalf("project Git detection failed: %+v", project)
	}
	if err = core.CreateSession(ctx, contracts.CreateSession{ProjectID: project.ID, Name: "Parent"}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(ctx)
	parent := snapshot.Sessions[0]
	settings := snapshot.Settings
	settings.General.WorktreeBranchPrefix = "fix"
	if err = core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	if err = core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkBranch, SessionID: parent.ID,
		Name: "Worktree branch", Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "main"}}); err != nil {
		t.Fatal(err)
	}
	after, _ := core.Snapshot(ctx)
	branch := after.Sessions[0]
	if branch.ID == parent.ID || !branch.TopLevel() || branch.CWD == parent.CWD ||
		branch.WorktreeID == "" || branch.WorktreeID == parent.WorktreeID ||
		branch.Branch == parent.Branch || branch.Branch != "fix/"+filepath.Base(branch.CWD) {
		t.Fatalf("branch did not take its own worktree: %+v", branch)
	}
	if filepath.Dir(branch.CWD) != filepath.Join(store.Directory(), "worktrees", filepath.Base(repository)) {
		t.Fatalf("branch worktree is outside the managed data directory: %s", branch.CWD)
	}
	if branch.SourceContext == nil || branch.SourceContext.CWD != branch.CWD || branch.SourceContext.CheckoutID != branch.WorktreeID {
		t.Fatalf("branch did not capture its own source context: %+v", branch.SourceContext)
	}
	actual, err := gitworkspace.Output(ctx, branch.CWD, "symbolic-ref", "--short", "HEAD")
	if err != nil || actual != branch.Branch {
		t.Fatalf("branch checkout does not carry its branch: %q, %v", actual, err)
	}
	const marker = "worktree-only.txt"
	const content = "only this checkout"
	if err := os.WriteFile(filepath.Join(branch.CWD, marker), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	request := contracts.SessionPathRequest{SessionID: branch.ID}
	listing, err := core.ListSessionDirectory(ctx, request)
	if err != nil || listing.Root != branch.CWD {
		t.Fatalf("session listing used the wrong checkout: %+v %v", listing, err)
	}
	var found bool
	for _, entry := range listing.Files {
		if entry.Name == ".git" {
			t.Fatal("session listing exposed the worktree's Git metadata marker")
		}
		if entry.Name == marker && entry.ReadOnly && entry.ProjectID == project.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("file from the conversation worktree missing: %+v", listing.Files)
	}
	request.Path = marker
	preview, err := core.PreviewSessionFile(ctx, request)
	if err != nil || preview.Content != content {
		t.Fatalf("session file preview = %+v %v", preview, err)
	}
	request.SessionID = parent.ID
	if _, err := core.PreviewSessionFile(ctx, request); err == nil {
		t.Fatal("parent conversation reached a file in another checkout")
	}
	parentAfter, _ := core.Snapshot(ctx)
	for _, session := range parentAfter.Sessions {
		if session.ID == parent.ID && (session.CWD != parent.CWD || session.Branch != parent.Branch || session.WorktreeID != parent.WorktreeID) {
			t.Fatalf("branch moved its parent checkout: %+v", session)
		}
	}
	projects := parentAfter.Projects
	for _, candidate := range projects {
		if candidate.ID == project.ID && len(candidate.Worktrees) != 2 {
			t.Fatalf("the new worktree was not registered: %+v", candidate.Worktrees)
		}
	}
}

func TestBranchIntoNewWorktreeRequiresProject(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = core.Close() }()
	ctx := context.Background()
	if err = core.CreateSession(ctx, contracts.CreateSession{Name: "Parent"}); err != nil {
		t.Fatal(err)
	}
	parent := core.state.Sessions[0]
	err = core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkBranch, SessionID: parent.ID,
		Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutNew}})
	if err == nil || !strings.Contains(err.Error(), "choose a project") {
		t.Fatalf("a branch without a project prepared a worktree: %v", err)
	}
	snapshot, _ := core.Snapshot(ctx)
	if len(snapshot.Sessions) != 1 {
		t.Fatal("a rejected worktree branch created a conversation")
	}
}
