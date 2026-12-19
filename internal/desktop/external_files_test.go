package desktop

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func linkedTestFile(t *testing.T, name, text string) (*App, contracts.LinkedFileResult) {
	t.Helper()
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	if err := os.WriteFile(filepath.Join(a.state.Projects[0].Path, name), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := a.service.(contracts.LinkedFileService).ReadLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: a.sessionID, Path: name})
	if err != nil {
		t.Fatal(err)
	}
	if file.File.AssetRef == "" {
		t.Fatalf("no managed file: %+v", file)
	}
	return a, file
}

func TestExternalFileStoreReusesResourceAndCollectsOnClientClose(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	ctx = externalFilesContext(ctx)
	defer cancel()
	app, result := linkedTestFile(t, "preview.html", "<h1>Preview</h1>")
	service := app.service
	first, err := externalFilePath(ctx, service, result, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := externalFilePath(ctx, service, result, false)
	if err != nil || first != second {
		t.Fatalf("same immutable preview created a second copy: %q %q %v", first, second, err)
	}
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Dir(first)); os.IsNotExist(err) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("client cancellation retained external-file temporary directory")
}

func TestExternalFilePathKeepsLocalAndDownloadsRemote(t *testing.T) {
	app, result := linkedTestFile(t, "报告.xlsx", "original binary\x00contents")
	service := app.service
	local, err := externalFilePath(t.Context(), service, result, true)
	if err != nil || local != filepath.FromSlash(result.AbsolutePath) {
		t.Fatalf("local file was copied or changed: %s %v", local, err)
	}
	remote, err := externalFilePath(t.Context(), service, result, false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(remote))
	data, err := os.ReadFile(remote)
	if err != nil || string(data) != "original binary\x00contents" || remote == local || filepath.Base(remote) != "报告.xlsx" {
		t.Fatalf("remote file did not use downloaded bytes: %s %v", remote, err)
	}
	result.File.Name = "../escape.xlsx"
	if _, err := externalFilePath(t.Context(), service, result, false); err == nil {
		t.Fatal("remote filename escaped temporary directory")
	}
}

func TestResolveWorkspaceFileReadsOnlyRemoteResources(t *testing.T) {
	app, resource := linkedTestFile(t, "index.html", "<h1>已缓存</h1>")
	service := app.service
	result := resource
	result.File.AssetRef = ""
	if err := os.WriteFile(filepath.FromSlash(result.AbsolutePath), []byte("<h1>预览</h1>"), 0600); err != nil {
		t.Fatal(err)
	}
	local, err := resolveWorkspaceFile(t.Context(), service, app.sessionID, result, true)
	if err != nil || local != filepath.FromSlash(result.AbsolutePath) {
		t.Fatalf("local preview was copied or resolved remotely: %s %v", local, err)
	}
	remote, err := resolveWorkspaceFile(t.Context(), service, app.sessionID, result, false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(remote))
	data, err := os.ReadFile(remote)
	if err != nil || string(data) != "<h1>预览</h1>" || remote == local || filepath.Base(remote) != "index.html" {
		t.Fatalf("remote preview did not use read bytes: %s %v", remote, err)
	}
	if err := os.Remove(filepath.FromSlash(result.AbsolutePath)); err != nil {
		t.Fatal(err)
	}
	result.File.AssetRef = resource.File.AssetRef
	cached, err := resolveWorkspaceFile(t.Context(), service, app.sessionID, result, false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(cached))
	if data, err := os.ReadFile(cached); err != nil || string(data) != "<h1>已缓存</h1>" {
		t.Fatalf("existing resource was re-read: %s %v", data, err)
	}
}
