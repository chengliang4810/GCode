package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestEngineDirectoryQueriesWithoutViewLock(t *testing.T) {
	path := t.TempDir()
	for range 2 {
		core := openStorageTestCore(t, t.TempDir())
		core.mu.Lock()
		result := make(chan error, 1)
		go func() {
			_, err := core.ListDirectories(context.Background(), contracts.DirectoryRequest{DeviceID: "local", Path: path})
			if err == nil {
				_, err = core.ListDirectoryLocations(context.Background(), contracts.DirectoryRequest{DeviceID: "local"})
			}
			result <- err
		}()
		var err error
		select {
		case err = <-result:
		case <-time.After(5 * time.Second):
			err = errors.New("directory query did not complete")
		}
		core.mu.Unlock()
		core.Close()
		if err != nil {
			t.Fatalf("engine browsing while view lock held: %v", err)
		}
	}
}
