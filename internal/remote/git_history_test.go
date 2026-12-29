package remote

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

func remoteGitProject(t *testing.T) (*gcodehost.Host, contracts.Project) {
	t.Helper()
	root := t.TempDir()
	ctx := t.Context()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "commit.gpgSign", "false"},
		{"commit", "--allow-empty", "-m", "初始提交"},
	} {
		if _, err := gitworkspace.Output(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return core, snapshot.Projects[0]
}

func TestRemoteGitHistoryUsesHostAndAuthentication(t *testing.T) {
	host, project := remoteGitProject(t)
	if err := host.CreateSession(t.Context(), contracts.CreateSession{ProjectID: project.ID}); err != nil {
		t.Fatal(err)
	}
	state, err := host.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	scope := contracts.GitHistoryRequest{SessionID: state.Sessions[0].ID, ProjectID: project.ID}
	devices, token := testPairedDevices(t, hostauth.Admin)
	handler, err := (Server{Core: host, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	client, err := NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result, err := client.ListGitHistory(t.Context(), scope)
	if err != nil || !result.Repository || len(result.Commits) != 1 || result.Commits[0].Subject != "初始提交" {
		t.Fatalf("remote history: %+v %v", result, err)
	}
	want, err := os.Stat(project.Path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(result.Root)
	if err != nil || !os.SameFile(want, got) {
		t.Fatalf("wrong checkout %q: %v", result.Root, err)
	}
	head, err := gitworkspace.Output(t.Context(), project.Path, "rev-parse", "HEAD")
	if err != nil || result.Commits[0].SHA != head {
		t.Fatalf("wrong revision: %+v %v", result.Commits[0], err)
	}
	if patch, err := client.GitPatch(t.Context(), contracts.GitPatchRequest{Scope: scope, SHA: head}); err != nil || patch != "" {
		t.Fatalf("empty commit patch %q: %v", patch, err)
	}
	if err := os.WriteFile(filepath.Join(project.Path, "note.txt"), []byte("remote patch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "note.txt"}, {"commit", "-m", "change"}} {
		if _, err := gitworkspace.Output(t.Context(), project.Path, args...); err != nil {
			t.Fatal(err)
		}
	}
	head, err = gitworkspace.Output(t.Context(), project.Path, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if patch, err := client.GitPatch(t.Context(), contracts.GitPatchRequest{Scope: scope, SHA: head}); err != nil || !strings.Contains(patch, "+remote patch") {
		t.Fatalf("remote patch %q: %v", patch, err)
	}
	scope.ProjectID = "different-project"
	if _, err := client.GitPatch(t.Context(), contracts.GitPatchRequest{Scope: scope, SHA: head}); err == nil {
		t.Fatal("patch accepted mismatched project")
	}
	if _, err := client.ListGitHistory(t.Context(), scope); err == nil {
		t.Fatal("accepted mismatched project")
	}
	for _, path := range []string{"/v1/git-history", "/v1/git-patch"} {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"sessionId":"host-session"}`))
		request.Header.Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous request accepted for %s: %d", path, response.Code)
		}
	}
}

func TestRemoteGitHistoryPreservesCommaRefs(t *testing.T) {
	host, project := remoteGitProject(t)
	ctx := t.Context()
	for _, args := range [][]string{
		{"branch", "topic,HEAD"},
		{"tag", "-a", "v1,stable", "-m", "annotated"},
		{"switch", "-c", "topic,a"},
		{"commit", "--allow-empty", "-m", "current"},
	} {
		if _, err := gitworkspace.Output(ctx, project.Path, args...); err != nil {
			t.Fatal(err)
		}
	}
	devices, token := testPairedDevices(t, hostauth.Admin)
	handler, err := (Server{Core: host, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	client, err := NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	scope := contracts.GitHistoryRequest{ProjectID: project.ID}
	local, err := host.ListGitHistory(ctx, scope)
	if err != nil || len(local.Commits) != 2 {
		t.Fatalf("local history: %+v %v", local, err)
	}
	remote, err := client.ListGitHistory(ctx, scope)
	if err != nil || len(remote.Commits) != len(local.Commits) {
		t.Fatalf("remote history: %+v %v", remote, err)
	}
	for i, want := range [][]string{{"HEAD -> topic,a"}, {"main", "tag: v1,stable", "topic,HEAD"}} {
		commit, received := local.Commits[i], remote.Commits[i]
		if received.SHA != commit.SHA || !slices.Equal(received.Refs, commit.Refs) {
			t.Errorf("remote commit %+v differs from local %+v", received, commit)
		}
		refs := slices.Clone(commit.Refs)
		slices.Sort(refs)
		if !slices.Equal(refs, want) {
			t.Errorf("commit %q refs = %q, want %q", commit.Subject, refs, want)
		}
	}
}
