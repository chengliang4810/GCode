package remote

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

func TestRemoteLinkedFilesReadOwningHostAndAuthenticate(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	workspace := t.TempDir()
	path := filepath.Join(workspace, "远程宿主 文件.md")
	if err := os.WriteFile(path, []byte("# host-only contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace}}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(t.Context())
	if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: snapshot.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ = core.Snapshot(t.Context())
	devices, token := testPairedDevices(t, hostauth.Read)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	listing, err := client.ListSessionFiles(t.Context(), contracts.SessionFilesRequest{SessionID: snapshot.Sessions[0].ID})
	if err != nil || listing.Root != workspace || len(listing.Files) != 1 || listing.Files[0].Name != filepath.Base(path) {
		t.Fatalf("remote session file listing = %+v, %v", listing, err)
	}
	events, err := client.Subscribe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-events:
		if event.Snapshot == nil {
			t.Fatal("remote stream did not begin with its authoritative snapshot")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("remote initial snapshot timed out")
	}
	result, err := client.ReadLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: snapshot.Sessions[0].ID, Path: filepath.Base(path)})
	canonicalPath, canonicalErr := filepath.EvalSymlinks(path)
	if canonicalErr != nil {
		t.Fatal(canonicalErr)
	}
	if err != nil || result.File.Content != "# host-only contents" || result.File.ReadOnly || result.AbsolutePath != filepath.ToSlash(canonicalPath) {
		t.Fatalf("host linked file = %+v, %v", result, err)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Kind != "file.read" {
				continue
			}
			// 元数据事件带的是被点名的域，不再是整份快照：按补丁契约应用一次就能看到宿主读出的缓冲区。
			if event.Snapshot != nil || event.Update == nil {
				t.Fatalf("remote file read published the wrong frame shape: %+v", event)
			}
			var patched contracts.Snapshot
			if _, err := event.Update.ApplyTo(&patched); err != nil {
				t.Fatalf("remote file read patch: %v", err)
			}
			if len(patched.Files) != 1 || patched.Files[0] != result.File {
				t.Fatalf("remote file read did not publish the returned loaded buffer: %+v", event)
			}
		case <-deadline:
			t.Fatal("remote linked file projection timed out")
		}
		break
	}
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	imagePath := filepath.Join(workspace, "host.png")
	if err := os.WriteFile(imagePath, imageBytes.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	result, err = client.ReadLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: snapshot.Sessions[0].ID, Path: imagePath})
	if err != nil || result.File.Kind != "image" {
		t.Fatalf("host image = %+v, %v", result, err)
	}
	data, err := client.ReadResource(t.Context(), result.File.AssetRef)
	if err != nil || !bytes.Equal(data, imageBytes.Bytes()) {
		t.Fatalf("remote managed image = %d bytes, %v", len(data), err)
	}
	workbook := []byte("PK\x03\x04\x00remote workbook")
	if err := os.WriteFile(filepath.Join(workspace, "report.xlsx"), workbook, 0600); err != nil {
		t.Fatal(err)
	}
	external, err := client.ReadLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: snapshot.Sessions[0].ID, Path: "report.xlsx"})
	if err != nil || external.File.Kind != contracts.FileExternal {
		t.Fatalf("remote workbook did not use external open: %+v %v", external, err)
	}
	data, err = client.ReadResource(t.Context(), external.File.AssetRef)
	if err != nil || !bytes.Equal(data, workbook) {
		t.Fatalf("remote external file download changed bytes: %v", err)
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, host.URL+"/v1/linked-files/read", strings.NewReader(`{"path":"`+filepath.ToSlash(path)+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated host read returned %d", response.StatusCode)
	}
	for _, body := range []string{`{"path":"/tmp/x","unknown":true}`, `{} {}`, `{"path":`} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, host.URL+"/v1/linked-files/read", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("invalid body %q returned %d", body, response.StatusCode)
		}
	}
	outside := filepath.Join(t.TempDir(), "unshared.txt")
	if err := os.WriteFile(outside, []byte("unshared test fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		request contracts.LinkedFileRequest
	}{
		{"missing source session", contracts.LinkedFileRequest{Path: path}},
		{"outside source workspace", contracts.LinkedFileRequest{SessionID: snapshot.Sessions[0].ID, Path: outside}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := client.ReadLinkedFile(t.Context(), test.request)
			if err == nil || result.File.Content != "" || result.File.AssetRef != "" {
				t.Fatal("unauthorized path returned a linked file")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.ReadLinkedFile(ctx, contracts.LinkedFileRequest{Path: path}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled remote read = %v", err)
	}
}
