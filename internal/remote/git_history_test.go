package remote

import (
	"net/http"
	"net/http/httptest"
	"os"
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
	scope.ProjectID = "different-project"
	if _, err := client.ListGitHistory(t.Context(), scope); err == nil {
		t.Fatal("accepted mismatched project")
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/git-history", strings.NewReader(`{"sessionId":"host-session"}`))
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request accepted: %d", response.Code)
	}
}
