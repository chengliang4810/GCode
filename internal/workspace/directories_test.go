package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestDirectoryBrowseLimitsAndSorting(t *testing.T) {
	dir := t.TempDir()
	files := &Files{}
	for i := 0; i <= contracts.DirectoryResultLimit+1; i++ {
		if i > 0 {
			name := fmt.Sprintf("dir-%04d", contracts.DirectoryResultLimit+1-i)
			if i == 1 {
				name = ".hidden"
			}
			if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
				t.Fatal(err)
			}
		}
		if i != 0 && i < contracts.DirectoryResultLimit-1 {
			continue
		}
		listing, err := files.ListDirectories(t.Context(), contracts.DirectoryRequest{Path: dir})
		if err != nil || len(listing.Entries) != min(i, contracts.DirectoryResultLimit) || listing.Truncated != (i > contracts.DirectoryResultLimit) {
			t.Fatalf("created %d directories, got %d, truncated %v: %v", i, len(listing.Entries), listing.Truncated, err)
		}
		if !slices.IsSortedFunc(listing.Entries, func(a, b contracts.DirectoryEntry) int { return strings.Compare(a.Path, b.Path) }) {
			t.Fatal("unstable directory order")
		}
		if i > 0 && i <= contracts.DirectoryResultLimit && (listing.Entries[0].Name != ".hidden" || !listing.Entries[0].Hidden) {
			t.Fatal("missing hidden directory")
		}
	}
}

func TestDirectoryScanLimitCountsFiles(t *testing.T) {
	dir := t.TempDir()
	const limit = directoryReadBatch + 1
	for i := range limit + 1 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprint(i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
		if i+1 < limit-1 {
			continue
		}
		got, err := readDirectories(t.Context(), dir, limit)
		if err != nil || len(got.Entries) != 0 || got.Truncated != (i+1 >= limit) {
			t.Fatalf("scanned %d: %+v %v", i+1, got, err)
		}
	}
}
