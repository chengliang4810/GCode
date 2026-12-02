package remote

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/storage"
)

func TestRemoteProjectFileBrowserUsesRegisteredHostRootWithoutSession(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	base := t.TempDir()
	project := filepath.Join(base, "workspace")
	folder := filepath.Join(project, "源码")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	const content = "package demo\n"
	if err := os.WriteFile(filepath.Join(folder, "main.go"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "outside.txt"), []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(t.Context(), contracts.Command{
		Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: project},
	}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil || len(state.Projects) != 1 || len(state.Sessions) != 0 {
		t.Fatalf("initial host state projects=%v sessions=%v err=%v", state.Projects, state.Sessions, err)
	}
	devices, token := testPairedDevices(t, ScopeRead)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	unauthed := httptest.NewRecorder()
	unauthedRequest := httptest.NewRequest(http.MethodPost, projectFilesPath, nil)
	unauthedRequest.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	handler.ServeHTTP(unauthed, unauthedRequest)
	if unauthed.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated project files status = %d", unauthed.Code)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	request := contracts.ProjectPathRequest{ProjectID: state.Projects[0].ID}
	root, err := client.ListProjectFiles(t.Context(), request)
	if err != nil || root.Root != project || len(root.Files) != 1 || root.Files[0].Path != "源码" {
		t.Fatalf("project root = %+v, %v", root, err)
	}
	request.Path = "源码"
	files, err := client.ListProjectFiles(t.Context(), request)
	if err != nil || len(files.Files) != 1 || files.Files[0].Path != "源码/main.go" || !files.Files[0].ReadOnly {
		t.Fatalf("folder = %+v, %v", files, err)
	}
	request.Path = files.Files[0].Path
	file, err := client.PreviewProjectFile(t.Context(), request)
	if err != nil || file.Content != content {
		t.Fatalf("preview = %+v, %v", file, err)
	}
	for _, invalid := range []string{"../outside.txt", filepath.ToSlash(filepath.Join(base, "outside.txt")), `..\outside.txt`} {
		request.Path = invalid
		if _, err := client.PreviewProjectFile(t.Context(), request); err == nil {
			t.Fatalf("project preview accepted an external path %q", invalid)
		}
	}
	if err := os.Symlink(base, filepath.Join(project, "escape")); err == nil {
		request.Path = "escape/outside.txt"
		if _, err := client.PreviewProjectFile(t.Context(), request); err == nil {
			t.Fatal("project preview followed a directory outside its root")
		}
		request.Path = "escape"
		if _, err := client.ListProjectFiles(t.Context(), request); err == nil {
			t.Fatal("project listing followed a directory outside its root")
		}
	}
	if _, err := client.ListProjectFiles(t.Context(), contracts.ProjectPathRequest{ProjectID: "missing"}); err == nil {
		t.Fatal("project listing accepted an unregistered root")
	}
	protected := filepath.Join(store.ConfigDirectory(), "server.json")
	if err := os.WriteFile(protected, []byte("test credential fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(protected, filepath.Join(project, "same-file.txt")); err == nil {
		request.Path = "same-file.txt"
		if _, err := client.PreviewProjectFile(t.Context(), request); err == nil {
			t.Fatal("project preview allowed a hard link to an application credential file")
		}
	}
}
