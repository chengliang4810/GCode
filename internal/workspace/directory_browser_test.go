package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestDirectoryQueriesHoldPermitUntilIOCompletes(t *testing.T) {
	dir := t.TempDir()
	for _, mode := range []string{"cancel", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			b := directoryBrowser{permits: make(chan struct{}, directoryBrowseWorkers), timeout: time.Minute}
			if mode == "timeout" {
				b.timeout = 250 * time.Millisecond
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			release := make(chan struct{})
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			started := make(chan struct{}, directoryBrowseWorkers)
			discarded := make(chan error, directoryBrowseWorkers)
			results := make(chan error, directoryBrowseWorkers)
			for range directoryBrowseWorkers {
				go func() {
					_, err := runDirectoryQuery(ctx, &b, "local", func(ctx context.Context) (*os.File, error) {
						started <- struct{}{}
						<-release
						return os.Open(dir)
					}, func(f *os.File) { discarded <- f.Close() })
					results <- err
				}()
			}
			for range directoryBrowseWorkers {
				select {
				case <-started:
				case <-time.After(3 * time.Second):
					t.Fatal("worker never entered")
				}
			}
			if mode == "cancel" {
				cancel()
			}
			for range directoryBrowseWorkers {
				err := <-results
				if mode == "cancel" && !errors.Is(err, context.Canceled) || mode == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal(err)
				}
			}
			query := func(ctx context.Context) (os.FileInfo, error) { return os.Stat(filepath.Join(dir, "unavailable")) }
			if _, err := runDirectoryQuery(t.Context(), &b, "local", query); !errors.Is(err, contracts.ErrDirectoryBrowseBusy) {
				t.Fatalf("blocked workers released early: %v", err)
			}
			// All workers discard their open handles when the caller has already left.
			close(release)
			for range directoryBrowseWorkers {
				select {
				case err := <-discarded:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("a worker leaked its directory handle")
				}
			}
			select {
			case b.permits <- struct{}{}:
				<-b.permits
			case <-time.After(5 * time.Second):
				t.Fatal("busy after completion")
			}
		})
	}
}

func TestDirectoryQueriesRejectUnavailableDeviceAndCancelledRequests(t *testing.T) {
	files := &Files{}
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := files.ListDirectories(ctx, contracts.DirectoryRequest{Path: dir}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := files.CreateDirectory(ctx, contracts.DirectoryCreateRequest{Parent: dir, Name: "new"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created on cancellation: %v", err)
	}
	if _, err := files.ListDirectories(t.Context(), contracts.DirectoryRequest{DeviceID: "remote", Path: dir}); err == nil {
		t.Fatal("invalid device")
	}
}
