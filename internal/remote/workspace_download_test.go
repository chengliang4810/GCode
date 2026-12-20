package remote

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

func TestWorkspaceStreamsCloseOnDeviceRevocation(t *testing.T) {
	for _, test := range []struct{ name, target string }{
		{"project", projectFileStreamPath + "?projectId=p1&path=notes.txt"},
		{"session", sessionFileStreamPath + "?sessionId=s1&path=notes.txt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			const size = 32 << 20
			core, id := hostProjectFile(t, "notes.txt", []byte("a"))
			if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: id}); err != nil {
				t.Fatal(err)
			}
			state, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(filepath.Join(state.Projects[0].Path, "notes.txt"), size); err != nil {
				t.Fatal(err)
			}
			target := strings.NewReplacer("p1", id, "s1", state.Sessions[0].ID).Replace(test.target)
			devices, token := testPairedDevices(t, hostauth.Read)
			handler, err := (Server{Core: core, Devices: devices}).Handler()
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(handler)
			defer server.Close()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+target, nil)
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
			if response.StatusCode != http.StatusOK || response.ContentLength != size {
				t.Fatalf("download status=%d length=%d", response.StatusCode, response.ContentLength)
			}
			var first [1]byte
			if _, err := io.ReadFull(response.Body, first[:]); err != nil || first[0] != 'a' {
				t.Fatalf("first byte=%q err=%v", first, err)
			}
			if err := devices.Revoke(devices.List()[0].ID); err != nil {
				t.Fatal(err)
			}
			received, err := io.Copy(io.Discard, response.Body)
			if received+1 >= size || !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("received %d bytes after revocation, %v", received, err)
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

func TestRevocationClosesBlockedWorkspaceReader(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	file, source := io.Pipe()
	defer source.Close()
	devices, token := testPairedDevices(t, hostauth.Read)
	device, err := devices.Authorize(token)
	if err != nil {
		t.Fatal(err)
	}
	revoked, active := devices.revocationSignal(device.ID)
	if !active {
		t.Fatal("device is not active")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		streamCtx, stop := cancelOnRevocation(r.Context(), revoked)
		defer stop()
		newDownloadResponseWriter(w, streamCtx, revoked).stream(file, 2)
	}))
	defer server.Close()
	go func() { _, _ = io.WriteString(source, "a") }()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if err := devices.Revoke(device.ID); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	if string(body) != "a" || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("body after revocation = %q, %v", body, err)
	}
	if _, err = io.WriteString(source, "b"); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("download reader remained open: %v", err)
	}
}
