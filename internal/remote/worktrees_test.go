package remote

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/hostauth"
)

func TestRemoteWorktreesAndCommit(t *testing.T) {
	ctx := t.Context()
	core, p := remoteGitProject(t)
	root, project := p.Path, p.ID
	devices := testDevices(t)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	client := func(scope hostauth.Scope) *Client {
		c, err := NewClient(server.URL, testDeviceToken(t, devices, scope))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	admin, control, read := client(hostauth.Admin), client(hostauth.Control), client(hostauth.Read)
	create := contracts.WorktreeCreateRequest{ProjectID: project, Base: "main"}
	if _, err := read.CreateWorktree(ctx, create); err == nil {
		t.Fatal("read-only client created worktree")
	}
	created, err := control.CreateWorktree(ctx, create)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := read.ListWorktrees(ctx, contracts.WorktreeListRequest{ProjectID: project})
	if err != nil || len(rows) != 2 || rows[1].Protection != "" || rows[1].Worktree.ID != created.ID {
		t.Fatalf("list: %+v %v", rows, err)
	}
	remove := contracts.WorktreeRemoveRequest{ProjectID: project, WorktreeID: created.ID, Head: rows[1].Head}
	if err := control.RemoveWorktree(ctx, remove); err == nil {
		t.Fatal("control client removed worktree")
	}
	if err := admin.RemoveWorktree(ctx, remove); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(created.Path); !os.IsNotExist(err) {
		t.Fatalf("worktree still exists: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "draft.txt"), []byte("save me"), 0600); err != nil {
		t.Fatal(err)
	}
	scope := contracts.GitHistoryRequest{ProjectID: project}
	state, err := read.GitStatus(ctx, scope)
	if err != nil || len(state.Unstaged) != 1 || state.Unstaged[0] != "draft.txt" {
		t.Fatalf("status: %+v, %v", state, err)
	}
	request := contracts.GitCommitRequest{Scope: scope, IncludeAll: true, Message: "save", Revision: state.Revision}
	if _, err := read.CommitGit(ctx, request); err == nil {
		t.Fatal("read-only client committed")
	}
	result, err := control.CommitGit(ctx, request)
	head, checkErr := gitworkspace.Output(ctx, root, "rev-parse", "HEAD")
	if err != nil || checkErr != nil || result.SHA != head {
		t.Fatalf("commit: %+v, %v", result, err)
	}
	if _, err := control.CommitGit(ctx, request); err == nil {
		t.Fatal("duplicate request committed")
	}
	history, err := read.ListGitHistory(ctx, scope)
	if err != nil || len(history.Commits) == 0 || history.Commits[0].SHA != result.SHA || history.Commits[0].Subject != "save" {
		t.Fatalf("history: %+v, %v", history, err)
	}
}
