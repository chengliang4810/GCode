package workspace

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestCacheLinkedImagePublishesCompleteResourceOnce(t *testing.T) {
	directory := t.TempDir()
	files := &Files{}
	data := bytes.Repeat([]byte("immutable image payload"), 4000)
	var workers sync.WaitGroup
	release := make(chan struct{})
	failures := make(chan error, 12)
	keys := make(chan string, 12)
	for range 12 {
		workers.Go(func() {
			<-release
			key, err := files.cacheLinkedFile(t.Context(), directory, ".png", data)
			if err != nil {
				failures <- err
				return
			}
			keys <- key
			published, err := os.ReadFile(filepath.Join(directory, "uploads", key))
			if err != nil || !bytes.Equal(published, data) {
				failures <- fmt.Errorf("concurrent publication exposed partial bytes: %v", err)
			}
		})
	}
	close(release)
	workers.Wait()
	close(failures)
	close(keys)
	for err := range failures {
		t.Error(err)
	}
	first := ""
	for key := range keys {
		if first == "" {
			first = key
		}
		if key != first {
			t.Errorf("concurrent publication used distinct resource keys: %q and %q", first, key)
		}
	}
	entries, err := os.ReadDir(filepath.Join(directory, "uploads"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("concurrent publication left %d files, want 1: %v", len(entries), err)
	}
}
