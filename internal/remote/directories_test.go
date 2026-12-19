package remote

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gcode/internal/contracts"

	"io"
	"net/http"
)

// The location list is a host query: a client must see the volumes of the
// machine that owns the files, not its own.
func TestRemoteDirectoryLocationsComeFromTheHost(t *testing.T) {
	core := openTestHost(t)
	client := remoteDirectoryTestClient(t, core)
	want, err := core.ListDirectoryLocations(context.Background(), contracts.DirectoryRequest{DeviceID: "local"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.ListDirectoryLocations(context.Background(), contracts.DirectoryRequest{DeviceID: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Locations) != len(want.Locations) || got.Locations[0].Path != want.Locations[0].Path || got.Locations[0].Kind != contracts.LocationHome {
		t.Fatalf("client locations %+v, host locations %+v", got.Locations, want.Locations)
	}
	if _, err := client.ListDirectoryLocations(context.Background(), contracts.DirectoryRequest{DeviceID: "unknown"}); err == nil {
		t.Fatal("host accepted an unknown device")
	}
	root := t.TempDir()
	for i := contracts.DirectoryResultLimit; i >= 0; i-- {
		if err := os.Mkdir(filepath.Join(root, fmt.Sprintf("folder-%04d", i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	listing, err := client.ListDirectories(context.Background(), contracts.DirectoryRequest{DeviceID: "local", Path: root})
	if err != nil || len(listing.Entries) != contracts.DirectoryResultLimit || !listing.Truncated {
		t.Fatalf("remote host result cap: entries=%d, truncated=%v, err=%v", len(listing.Entries), listing.Truncated, err)
	}
	for i := 1; i < len(listing.Entries); i++ {
		if listing.Entries[i-1].Path >= listing.Entries[i].Path {
			t.Fatal("remote directory paths are not sorted")
		}
	}
	if _, err := client.ListDirectories(context.Background(), contracts.DirectoryRequest{DeviceID: "unknown", Path: root}); err == nil {
		t.Fatal("host browsed a directory for an unknown device")
	}
}

// The creation route must write on the host that owns the files, and the client
// must learn the new folder's listing instead of guessing it.
func TestRemoteDirectoryCreationWritesOnTheHost(t *testing.T) {
	core := openTestHost(t)
	client := remoteDirectoryTestClient(t, core)
	parent := t.TempDir()
	created, err := client.CreateDirectory(context.Background(), contracts.DirectoryCreateRequest{DeviceID: "local", Parent: parent, Name: "remote-folder"})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.ToSlash(filepath.Join(parent, "remote-folder"))
	if created.Path != want || created.DeviceID != "local" || len(created.Entries) != 0 {
		t.Fatalf("remote creation: %+v", created)
	}
	if info, err := os.Stat(filepath.Join(parent, "remote-folder")); err != nil || !info.IsDir() {
		t.Fatalf("folder was not created on the host: %v", err)
	}
	if _, err := client.CreateDirectory(context.Background(), contracts.DirectoryCreateRequest{DeviceID: "local", Parent: parent, Name: "remote-folder"}); err == nil {
		t.Fatal("the host accepted a duplicate folder name")
	}
	if _, err := client.CreateDirectory(context.Background(), contracts.DirectoryCreateRequest{DeviceID: "local", Parent: parent, Name: "../escape"}); err == nil {
		t.Fatal("the host accepted a nested folder name")
	}
}

func remoteDirectoryTestClient(t *testing.T, core contracts.Service) *Client {
	t.Helper()
	devices, token := testPairedDevices(t, ScopeAdmin)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestRemoteDirectoryTruncatedStateRoundTrip(t *testing.T) {
	w := httptest.NewRecorder()
	want := contracts.DirectoryLocations{DeviceID: "local", Truncated: true, Locations: []contracts.DirectoryLocation{
		{Name: "Home", Path: "/host", Kind: contracts.LocationHome},
	}}
	writeJSON(w, want)
	got, err := decodeResponse[contracts.DirectoryLocations](w.Result(), 0)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("location state round trip: %+v, %v", got, err)
	}
}

func TestRemoteDirectoryCallerDeadline(t *testing.T) {
	for _, locations := range []bool{false, true} {
		t.Run(fmt.Sprint(locations), func(t *testing.T) {
			entered := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				close(entered)
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
					t.Error("server request was not cancelled")
				}
			}))
			defer server.Close()
			client, err := NewClient(server.URL, "0123456789abcdef0123456789abcdef")
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				var err error
				if locations {
					_, err = client.ListDirectoryLocations(ctx, contracts.DirectoryRequest{DeviceID: "local"})
				} else {
					_, err = client.ListDirectories(ctx, contracts.DirectoryRequest{DeviceID: "local"})
				}
				result <- err
			}()
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("remote host query was not reached")
			}
			select {
			case err := <-result:
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("remote caller deadline: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("remote directory caller did not honor its deadline")
			}
		})
	}
}
