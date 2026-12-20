package remote

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestBinaryFileUploadStoresBytesOnHost(t *testing.T) {
	core, store := openStoredHost(t, t.TempDir())
	client := openTestClient(t, core)
	source := filepath.Join(t.TempDir(), "client report.pdf")
	payload := []byte("%PDF-1.7\n\x00\xffbinary data")
	if err := os.WriteFile(source, payload, 0600); err != nil {
		t.Fatal(err)
	}
	items, err := client.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
		Paths: []string{source}, ReferenceFiles: true,
	})
	if err != nil || len(items) != 1 {
		t.Fatalf("binary file upload failed: %+v, %v", items, err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	data, err := client.ReadResource(t.Context(), items[0].AssetRef)
	if err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("host resource lost uploaded bytes: %q, %v", data, err)
	}
	path := filepath.Join(store.Directory(), "uploads", items[0].ID)
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, payload) || filepath.Ext(path) != ".pdf" {
		t.Fatalf("host file is unavailable to agent tools: %q, %v", data, err)
	}
}

func TestAttachmentBatchKeepsSourceSessionForEveryUpload(t *testing.T) {
	home := t.TempDir()
	core, store := openStoredHost(t, home)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	before, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	session := before.Sessions[0]
	original := store.Directory()
	if err := core.ChangeStorage(t.Context(), contracts.ChangeStorage{Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core, store = openStoredHost(t, home)
	client := openTestClient(t, core)
	if session.StorageRootID == store.ActiveRootID() {
		t.Fatal("host kept the original directory")
	}
	path := filepath.Join(t.TempDir(), "local.txt")
	if err := os.WriteFile(path, []byte("local file"), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := client.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
		SessionID: session.ID, Paths: []string{path},
		Clipboard: &contracts.ClipboardAttachment{Name: "clipboard.txt", Data: []byte("clipboard")},
	})
	if err != nil || len(items) != 2 {
		t.Fatalf("uploaded batch = %+v, error %v", items, err)
	}
	for i, want := range []string{"local file", "clipboard"} {
		item := items[i]
		if item.StorageRootID != session.StorageRootID {
			t.Fatalf("lost source session for %s", item.Name)
		}
		data, err := os.ReadFile(filepath.Join(original, "uploads", item.ID))
		if err != nil || string(data) != want {
			t.Fatalf("host saved %q, %v", data, err)
		}
	}
}

func assertStoredUploads(t *testing.T, core *gcodehost.Host, store *storage.Store, count int) {
	t.Helper()
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(store.Directory(), "uploads"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(snapshot.Attachments) != count || len(entries) != count {
		t.Fatalf("found %d attachments and %d files, want %d", len(snapshot.Attachments), len(entries), count)
	}
}

type unreadUpload struct{ t *testing.T }

func (r unreadUpload) Read([]byte) (int, error) {
	r.t.Error("oversized upload body was read")
	return 0, io.EOF
}

type generatedUpload struct{}

func (generatedUpload) Read(data []byte) (int, error) {
	for i := range data {
		data[i] = 'x'
	}
	return len(data), nil
}

func TestAttachmentChunkedUploadRejectsActualOversize(t *testing.T) {
	core, store := openStoredHost(t, t.TempDir())
	devices, token := testPairedDevices(t, hostauth.Admin)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/attachments?name=large.bin",
		io.LimitReader(generatedUpload{}, contracts.MaxAttachmentBytes+1))
	request.ContentLength = -1
	request.Header.Set("Content-Type", "application/octet-stream")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize upload: %d", response.Code)
	}
	assertStoredUploads(t, core, store, 0)
}

func TestAttachmentUploadEnforcesBinaryBoundaryBeforeImport(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, body string
		length                  int64
		want                    int
	}{
		{"binary", "application/octet-stream", "binary\x00payload", 14, http.StatusOK},
		{"unknown length", "application/octet-stream", "chunked", -1, http.StatusOK},
		{"truncated", "application/octet-stream", "short", 20, http.StatusBadRequest},
		{"empty", "application/octet-stream", "", 0, http.StatusBadRequest},
		{"old JSON removed", "application/json", `{"clipboard":{"data":"eA=="}}`, -1, http.StatusUnsupportedMediaType},
		{"oversized declaration", "application/octet-stream", "", contracts.MaxAttachmentBytes + 1, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core, store := openStoredHost(t, t.TempDir())
			devices, token := testPairedDevices(t, hostauth.Admin)
			handler, err := (Server{Core: core, Devices: devices}).Handler()
			if err != nil {
				t.Fatal(err)
			}
			var reader io.Reader = strings.NewReader(tc.body)
			if tc.length > contracts.MaxAttachmentBytes {
				reader = unreadUpload{t}
			}
			request := httptest.NewRequest(http.MethodPost, "/v1/attachments?"+url.Values{"name": {"测试报告.bin"}}.Encode(), reader)
			request.ContentLength = tc.length
			request.Header.Set("Content-Type", tc.contentType)
			request.Header.Set("Authorization", "Bearer "+token)
			request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if tc.want != http.StatusOK {
				assertStoredUploads(t, core, store, 0)
				return
			}
			assertStoredUploads(t, core, store, 1)
			items, err := decodeResponse[[]contracts.Attachment](response.Result(), 64<<10)
			if err != nil || len(items) != 1 {
				t.Fatalf("attachment receipt: %v, %v", items, err)
			}
			data, err := core.ReadResource(t.Context(), items[0].AssetRef)
			if err != nil || string(data) != tc.body {
				t.Fatalf("stored upload: %q, %v", data, err)
			}
		})
	}
}

func TestAttachmentBatchRejectsOversizeBeforeAnyUpload(t *testing.T) {
	var calls int
	host := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer host.Close()
	client, err := NewClient(host.URL, strings.Repeat("upload-test", 3))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var paths []string
	for i := 0; i < 5; i++ {
		path := filepath.Join(t.TempDir(), "large.bin")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(contracts.MaxAttachmentBytes); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		paths = append(paths, path)
	}
	_, err = client.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{Paths: paths})
	if err == nil || calls != 0 {
		t.Fatalf("oversized batch uploaded data: %v calls=%d", err, calls)
	}
}

func TestRejectedSecondAttachmentRemovesAlreadyAcceptedFile(t *testing.T) {
	core, store := openStoredHost(t, t.TempDir())
	client := openTestClient(t, core)
	good := filepath.Join(t.TempDir(), "valid.txt")
	if err := os.WriteFile(good, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := client.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
		Paths:     []string{good},
		Clipboard: &contracts.ClipboardAttachment{Name: "invalid.png", Data: []byte("\x89PNG\r\n\x1a\n")},
	})
	if err == nil {
		t.Fatal("host accepted a truncated image")
	}
	assertStoredUploads(t, core, store, 0)
}
