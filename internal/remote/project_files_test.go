package remote

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

func hostProjectFile(t *testing.T, name string, body []byte) (*gcodehost.Host, string) {
	t.Helper()
	core := openTestHost(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, name), body, 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return core, state.Projects[0].ID
}

func TestProjectDownloadResponsePolicy(t *testing.T) {
	for _, tc := range []struct {
		name, byteRange, body string
		status                int
		revoke                bool
	}{
		{name: "full", body: "text fixture", status: http.StatusOK},
		{name: "range", byteRange: "bytes=0-3", body: "text", status: http.StatusPartialContent},
		{name: "revoked during read", status: http.StatusUnauthorized, revoke: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			devices, token := testPairedDevices(t, hostauth.Read)
			core, id := hostProjectFile(t, "notes.txt", []byte("text fixture"))
			handler, err := (Server{Core: core, Devices: devices}).Handler()
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, projectDownloadPath+"?projectId="+id+"&path=notes.txt", nil)
			req.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
			req.Header.Set("Authorization", "Bearer "+token)
			if tc.byteRange != "" {
				req.Header.Set("Range", tc.byteRange)
			}
			w := &eventDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
			if tc.revoke {
				device, err := devices.Authorize(token)
				if err != nil {
					t.Fatal(err)
				}
				revoked, active := devices.revocationSignal(device.ID)
				if !active {
					t.Fatal("device is not active")
				}
				output := newDownloadResponseWriter(w, t.Context(), revoked)
				data, err := core.ReadProjectFileDownload(t.Context(), contracts.ProjectPathRequest{ProjectID: id, Path: "notes.txt"})
				if err != nil {
					t.Fatal(err)
				}
				if err := devices.Revoke(device.ID); err != nil {
					t.Fatal(err)
				}
				output.projectFile(req, data, nil)
			} else {
				handler.ServeHTTP(w, req)
			}
			if w.Code != tc.status {
				t.Fatalf("download status = %d, want %d", w.Code, tc.status)
			}
			if tc.revoke {
				if w.Header().Get("ETag") != "" || len(w.deadlines) != 0 {
					t.Fatal("revoked download started a file response")
				}
				return
			}
			if w.Body.String() != tc.body || !w.Flushed {
				t.Fatal("download did not flush the expected bytes")
			}
			if got := w.deadlines; len(got) != 2 || got[0].IsZero() || !got[1].IsZero() {
				t.Fatalf("want a write deadline followed by a clear, got %v", got)
			}
		})
	}
}

type countingDownloadWriter struct{ written *int64 }

func (w countingDownloadWriter) Write(p []byte) (int, error) {
	*w.written += int64(len(p))
	return len(p), nil
}

func TestRemoteProjectFileBrowserUsesRegisteredHostRootWithoutSession(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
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
	if err := core.CreateProject(t.Context(), contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: project},
	}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil || len(state.Projects) != 1 || len(state.Sessions) != 0 {
		t.Fatalf("initial host state projects=%v sessions=%v err=%v", state.Projects, state.Sessions, err)
	}
	devices, token := testPairedDevices(t, hostauth.Read)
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
	absolute := request
	absolute.Path = filepath.ToSlash(filepath.Join(folder, "main.go"))
	download, err := client.DownloadProjectFile(t.Context(), absolute, "")
	if err != nil || string(download.Data) != content {
		t.Fatalf("absolute download = %q, %v", download.Data, err)
	}
	file, err := client.PreviewProjectFile(t.Context(), request)
	if err != nil || file.Content != content {
		t.Fatalf("preview = %+v, %v", file, err)
	}
	t.Run("download", func(t *testing.T) {
		name := filepath.Join(folder, "图片 + #.bin")
		request := contracts.ProjectPathRequest{ProjectID: request.ProjectID, Path: "源码/图片 + #.bin"}
		if err := os.WriteFile(name, []byte{0, 255}, 0600); err != nil {
			t.Fatal(err)
		}
		preview, err := client.PreviewProjectFile(t.Context(), request)
		if err != nil || !preview.Unavailable || preview.Content != "" {
			t.Fatalf("binary preview = %+v, %v", preview, err)
		}
		var streamed bytes.Buffer
		if err := client.CopyProjectFile(t.Context(), request, &streamed); err != nil || streamed.String() != "\x00\xff" {
			t.Fatalf("streamed download = %q, %v", streamed.String(), err)
		}
		first, err := client.DownloadProjectFile(t.Context(), request, "")
		if err != nil || first.NotModified || first.ETag == "" || string(first.Data) != "\x00\xff" {
			t.Fatalf("initial download = %+v, %v", first, err)
		}
		cached, err := client.DownloadProjectFile(t.Context(), request, `"other", W/`+first.ETag)
		if err != nil || !cached.NotModified || cached.Data != nil || cached.ETag != first.ETag {
			t.Fatalf("conditional download = %+v, %v", cached, err)
		}
		if err := os.WriteFile(name, []byte{0, 254}, 0600); err != nil {
			t.Fatal(err)
		}
		changed, err := client.DownloadProjectFile(t.Context(), request, first.ETag)
		if err != nil || changed.NotModified || changed.ETag == first.ETag || string(changed.Data) != "\x00\xfe" {
			t.Fatalf("updated download = %+v, %v", changed, err)
		}
		unauthenticated := httptest.NewRequest(http.MethodGet, projectDownloadPath+"?projectId="+request.ProjectID+"&path=ignored", nil)
		unauthenticated.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
		unauthenticated.Header.Set("If-None-Match", "*")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, unauthenticated)
		if response.Code != http.StatusUnauthorized || response.Header().Get("ETag") != "" {
			t.Fatalf("unauthenticated download status = %d", response.Code)
		}
		streamRequest := httptest.NewRequest(http.MethodGet, projectFileStreamPath+"?projectId="+request.ProjectID+"&path=ignored", nil)
		streamRequest.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, streamRequest)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated stream status = %d", response.Code)
		}
		for _, invalid := range []string{"", "源码", ".git/config", "../outside.txt", filepath.ToSlash(filepath.Join(base, "outside.txt")), `..\outside.txt`} {
			request.Path = invalid
			if err := client.CopyProjectFile(t.Context(), request, io.Discard); err == nil {
				t.Fatalf("stream allowed invalid path %q", invalid)
			}
			if _, err := client.DownloadProjectFile(t.Context(), request, "*"); err == nil {
				t.Fatalf("download allowed invalid path %q", invalid)
			}
		}
		if _, err := client.DownloadProjectFile(t.Context(), contracts.ProjectPathRequest{ProjectID: "missing", Path: "main.go"}, ""); err == nil {
			t.Fatal("download accepted an unregistered project")
		}
	})
	t.Run("large download", func(t *testing.T) {
		const size = contracts.ProjectFileDownloadLimit + 1
		name := filepath.Join(folder, "large.txt")
		file, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		err = file.Truncate(size)
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("create large file: %v, %v", err, closeErr)
		}
		request := contracts.ProjectPathRequest{ProjectID: request.ProjectID, Path: "源码/large.txt"}
		preview, err := client.PreviewProjectFile(t.Context(), request)
		if err != nil || !preview.Unavailable || preview.Content != "" {
			t.Fatalf("large preview = %+v, %v", preview, err)
		}
		var written int64
		dst := countingDownloadWriter{written: &written}
		if err := client.CopyProjectFile(t.Context(), request, dst); err != nil || written != size {
			t.Fatalf("large stream = %d bytes, %v", written, err)
		}
		if _, err := client.DownloadProjectFile(t.Context(), request, ""); err == nil {
			t.Fatal("cached download accepted a file above its size limit")
		}
	})
	for _, invalid := range []string{"../outside.txt", filepath.ToSlash(filepath.Join(base, "outside.txt")), `..\outside.txt`} {
		request.Path = invalid
		if _, err := client.PreviewProjectFile(t.Context(), request); err == nil {
			t.Fatalf("project preview accepted an external path %q", invalid)
		}
	}
	if err := os.Symlink(base, filepath.Join(project, "escape")); err == nil {
		request.Path = "escape/outside.txt"
		if _, err := client.DownloadProjectFile(t.Context(), request, ""); err == nil {
			t.Fatal("download followed a directory outside its root")
		}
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
		if _, err := client.DownloadProjectFile(t.Context(), request, ""); err == nil {
			t.Fatal("download allowed a hard link to an application credential file")
		}
		if _, err := client.PreviewProjectFile(t.Context(), request); err == nil {
			t.Fatal("project preview allowed a hard link to an application credential file")
		}
	}
}
