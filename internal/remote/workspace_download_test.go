package remote

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"gcode/internal/contracts"
)

type workspaceDownloadCore struct {
	contracts.Service
	file io.ReadCloser
}

func (c workspaceDownloadCore) OpenProjectFile(context.Context, contracts.ProjectPathRequest) (io.ReadCloser, int64, error) {
	return c.file, 2, nil
}

func (c workspaceDownloadCore) OpenSessionFile(context.Context, contracts.SessionPathRequest) (io.ReadCloser, int64, error) {
	return c.file, 2, nil
}

type acknowledgedDownload struct {
	*io.PipeReader
	closed chan struct{}
}

func (f acknowledgedDownload) Close() error {
	close(f.closed)
	return f.PipeReader.Close()
}

func TestWorkspaceStreamsCloseOnDeviceRevocation(t *testing.T) {
	for _, test := range []struct{ name, target string }{
		{"project", projectFileStreamPath + "?projectId=p1&path=notes.txt"},
		{"session", sessionFileStreamPath + "?sessionId=s1&path=notes.txt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			reader, source := io.Pipe()
			file := acknowledgedDownload{PipeReader: reader, closed: make(chan struct{})}
			devices, token := testPairedDevices(t, ScopeRead)
			handler, err := (Server{Core: workspaceDownloadCore{file: file}, Devices: devices}).Handler()
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(handler)
			defer server.Close()
			defer source.Close()
			go func() { _, _ = io.WriteString(source, "a") }()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+test.target, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
			req.Header.Set("Authorization", "Bearer "+token)
			response, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK || response.ContentLength != 2 {
				t.Fatalf("download status=%d length=%d", response.StatusCode, response.ContentLength)
			}
			var first [1]byte
			if _, err := io.ReadFull(response.Body, first[:]); err != nil || first[0] != 'a' {
				t.Fatalf("first byte=%q err=%v", first, err)
			}
			if err := devices.Revoke(devices.List()[0].ID); err != nil {
				t.Fatal(err)
			}
			select {
			case <-file.closed:
			case <-ctx.Done():
				t.Fatal("revocation did not close the download source")
			}
			if rest, err := io.ReadAll(response.Body); len(rest) != 0 || err != io.ErrUnexpectedEOF {
				t.Fatalf("after revocation: got %d bytes, err=%v", len(rest), err)
			}
		})
	}
}

func TestParseWorkspaceDownloadQuery(t *testing.T) {
	for _, scope := range []string{"projectId", "sessionId"} {
		t.Run(scope, func(t *testing.T) {
			for _, test := range []struct {
				name  string
				query string
				valid bool
			}{
				{"encoded path", scope + "=fixture&path=notes%2Ffile+name.txt", true},
				{"missing scope", "path=file.txt", false},
				{"empty path", scope + "=fixture&path=", false},
				{"duplicate scope", scope + "=fixture&" + scope + "=other&path=file.txt", false},
				{"duplicate path", scope + "=fixture&path=file.txt&path=other.txt", false},
				{"unknown field", scope + "=fixture&path=file.txt&unused=value", false},
				{"invalid escape", scope + "=fixture&path=%ZZ", false},
			} {
				t.Run(test.name, func(t *testing.T) {
					id, path, ok := parseWorkspaceDownloadQuery(test.query, scope)
					if ok != test.valid {
						t.Fatalf("valid = %v, want %v", ok, test.valid)
					}
					if ok && (id != "fixture" || path != "notes/file name.txt") {
						t.Fatalf("decoded ID and path = %q, %q", id, path)
					}
				})
			}
		})
	}
}
