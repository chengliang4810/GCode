package diagnostics

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureExportFiltersFilesAndScrubsAgain(t *testing.T) {
	dir := t.TempDir()
	call := filepath.Join(dir, "model-wire", "call-privateid")
	if err := os.MkdirAll(call, 0700); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		"metadata.json":    "{\"httpStatus\":200,\"authorization\":\"Bearer sensitive-header\"}",
		"request.json":     "{\"temperature\":0.25,\"input\":\"secret-from-hook\",\"secret\":\"other-secret\",\"image\":\"data:image/jpeg;base64,AAAAAA==\"}",
		"response.body":    "data: {\"choices\":[{\"delta\":{\"content\":\"secret-\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"from-hook\"}}]}\n\ndata: [DONE]\n\n",
		"credentials.json": "forbidden",
	} {
		if err := os.WriteFile(filepath.Join(call, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(call, filepath.Join(dir, "model-wire", "call-link"))
	data, err := Export(t.Context(), dir, Summary{Sessions: 2}, NewRedactor("secret-from-hook"))
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 4 {
		t.Fatalf("unexpected number of files: %d", len(archive.File))
	}
	for _, f := range archive.File {
		if strings.Contains(f.Name, "privateid") || strings.Contains(f.Name, "credentials") {
			t.Fatal(f.Name)
		}
		stream, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(stream)
		if err != nil {
			t.Fatal(err)
		}
		if err = stream.Close(); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"sensitive-header", "secret-", "other-secret", "from-hook", "AAAAAA", "forbidden"} {
			if bytes.Contains(body, []byte(secret)) {
				t.Fatalf("%s has a sensitive value", f.Name)
			}
		}
		if strings.HasSuffix(f.Name, ".json") && !json.Valid(body) {
			t.Fatalf("invalid JSON %s", f.Name)
		}
		if strings.HasSuffix(f.Name, "response.body") && !bytes.Contains(body, []byte("[DONE]")) {
			t.Fatal("lost end event")
		}
		if strings.HasSuffix(f.Name, "request.json") && !bytes.Contains(body, []byte("0.25")) {
			t.Fatal("request parameters lost")
		}
	}
}

func TestRedactsEmbeddedCredentialsAndAttachments(t *testing.T) {
	r := NewRedactor("s3cRet=ABC")
	for _, v := range []string{"?api_key=private-one&foo=bar", "Authorization: Bearer private-two", "https://name:private-three@host", "Token=private-four", "https://x/?q=s3cRet%3DABC", "-----BEGIN OPENSSH PRIVATE KEY-----\nprivate-key\n-----END OPENSSH PRIVATE KEY-----"} {
		got := r.Text(v)
		if strings.Contains(got, "private-") || strings.Contains(got, "s3cRet") || !strings.Contains(got, Hidden) {
			t.Errorf("redaction failed for %q", v)
		}
	}
	if string(r.Stream([]byte("data: ok\n\ndata: not-json\n\n"))) != "data: ok\n\ndata: not-json\n\n" {
		t.Fatal("changed safe raw events")
	}
}
