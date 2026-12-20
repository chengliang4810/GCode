package remote

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

func TestRemoteSessionDirectoryChecksDeviceScopeAndUsesSessionCWD(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	if err := core.CreateSession(t.Context(), contracts.CreateSession{Name: "Independent workspace"}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("host sessions = %+v, %v", state.Sessions, err)
	}
	session := state.Sessions[0]
	folder := filepath.Join(session.CWD, "docs")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	const filename = "检查.md"
	const relative = "docs/" + filename
	const content = "# 宿主工作目录\n"
	if err := os.WriteFile(filepath.Join(folder, filename), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	external := filepath.Join(outside, "external.txt")
	if err := os.WriteFile(external, []byte("outside this session"), 0600); err != nil {
		t.Fatal(err)
	}

	devices, token := testPairedDevices(t, hostauth.Read)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{sessionDirectoryPath, sessionPreviewPath} {
		request := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader("{}"))
		request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("%s without device bearer: got %d", endpoint, recorder.Code)
		}
	}
	payload, err := json.Marshal(map[string]string{"sessionId": session.ID, "root": outside, "path": ""})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, sessionDirectoryPath, bytes.NewReader(payload))
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("caller-supplied root: got HTTP %d", recorder.Code)
	}

	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	filesRequest := contracts.SessionPathRequest{SessionID: session.ID}
	listing, err := client.ListSessionDirectory(t.Context(), filesRequest)
	if err != nil || listing.Root != session.CWD || len(listing.Files) != 1 || listing.Files[0].Kind != "directory" {
		t.Fatalf("session CWD = %+v, %v", listing, err)
	}
	filesRequest.Path = "docs"
	listing, err = client.ListSessionDirectory(t.Context(), filesRequest)
	if err != nil || len(listing.Files) != 1 || listing.Files[0].Path != relative || !listing.Files[0].ReadOnly {
		t.Fatalf("session folder = %+v, %v", listing, err)
	}
	filesRequest.Path = relative
	preview, err := client.PreviewSessionFile(t.Context(), filesRequest)
	if err != nil || preview.Content != content {
		t.Fatalf("session file = %+v, %v", preview, err)
	}
	var streamed bytes.Buffer
	if err := client.CopySessionFile(t.Context(), filesRequest, &streamed); err != nil || streamed.String() != content {
		t.Fatalf("session stream = %q, %v", streamed.String(), err)
	}
	for _, invalid := range []string{"..", `..\external.txt`, filepath.ToSlash(external)} {
		filesRequest.Path = invalid
		if _, err := client.ListSessionDirectory(t.Context(), filesRequest); err == nil {
			t.Fatalf("session listing accepted %q", invalid)
		}
		if _, err := client.PreviewSessionFile(t.Context(), filesRequest); err == nil {
			t.Fatalf("session preview accepted %q", invalid)
		}
		if err := client.CopySessionFile(t.Context(), filesRequest, io.Discard); err == nil {
			t.Fatalf("session stream accepted %q", invalid)
		}
	}
	if err := os.Symlink(outside, filepath.Join(session.CWD, "escape")); err == nil {
		filesRequest.Path = "escape"
		if _, err := client.ListSessionDirectory(t.Context(), filesRequest); err == nil {
			t.Fatal("session listing followed a link outside its CWD")
		}
		filesRequest.Path = "escape/external.txt"
		if _, err := client.PreviewSessionFile(t.Context(), filesRequest); err == nil {
			t.Fatal("session preview followed a link outside its CWD")
		}
	}
	filesRequest.SessionID, filesRequest.Path = "missing", relative
	if _, err := client.PreviewSessionFile(t.Context(), filesRequest); err == nil {
		t.Fatal("session preview accepted an unknown conversation")
	}
}
