package workspace

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

func (e *Files) ListDirectories(ctx context.Context, request contracts.DirectoryRequest) (contracts.DirectoryListing, error) {
	return runDirectoryQuery(ctx, &hostDirectoryBrowser, request.DeviceID, func(ctx context.Context) (contracts.DirectoryListing, error) {
		return readDirectories(ctx, request.Path, contracts.DirectoryScanLimit)
	})
}

func readDirectories(ctx context.Context, path string, limit int) (contracts.DirectoryListing, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return contracts.DirectoryListing{}, err
	}
	if err := ctx.Err(); err != nil {
		return contracts.DirectoryListing{}, err
	}
	if path == "" || path == "~" {
		path = home
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return contracts.DirectoryListing{}, err
	}
	if err := ctx.Err(); err != nil {
		return contracts.DirectoryListing{}, err
	}
	dir, err := os.Open(path)
	if err != nil {
		return contracts.DirectoryListing{}, err
	}
	defer dir.Close()
	result := contracts.DirectoryListing{DeviceID: "local", Path: filepath.ToSlash(path), Parent: filepath.ToSlash(filepath.Dir(path)), Home: filepath.ToSlash(home)}
	for scanned := 0; scanned < limit; {
		if err := ctx.Err(); err != nil {
			return contracts.DirectoryListing{}, err
		}
		entries, readErr := dir.ReadDir(min(directoryReadBatch, limit-scanned))
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return contracts.DirectoryListing{}, err
			}
			scanned++
			if !entry.IsDir() {
				continue
			}
			if len(result.Entries) == contracts.DirectoryResultLimit {
				result.Truncated = true
				break
			}
			result.Entries = append(result.Entries, contracts.DirectoryEntry{Name: entry.Name(), Path: filepath.ToSlash(filepath.Join(path, entry.Name())), Hidden: strings.HasPrefix(entry.Name(), ".")})
		}
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return contracts.DirectoryListing{}, readErr
		}
		if result.Truncated || errors.Is(readErr, io.EOF) {
			break
		}
		// Do not read another batch just to prove EOF at the scan boundary.
		// Truncated conservatively means completeness is not guaranteed.
		if scanned == limit {
			result.Truncated = true
		}
	}
	// ReadDir(n) follows filesystem order. Keep the returned subset in stable
	// path order without ever materializing an unbounded directory listing.
	slices.SortFunc(result.Entries, func(a, b contracts.DirectoryEntry) int {
		return strings.Compare(a.Path, b.Path)
	})
	return result, nil
}
