package workspace

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"gcode/internal/contracts"
)

func (e *Files) ListDirectoryLocations(ctx context.Context, request contracts.DirectoryRequest) (contracts.DirectoryLocations, error) {
	return runDirectoryQuery(ctx, &hostDirectoryBrowser, request.DeviceID, func(ctx context.Context) (contracts.DirectoryLocations, error) {
		home, err := os.UserHomeDir()
		if err != nil {
			return contracts.DirectoryLocations{}, err
		}
		if err := ctx.Err(); err != nil {
			return contracts.DirectoryLocations{}, err
		}
		return directoryLocations(ctx, home, volumeRoots())
	})
}

func directoryLocations(ctx context.Context, home string, roots []string) (contracts.DirectoryLocations, error) {
	result := contracts.DirectoryLocations{DeviceID: "local"}
	if home != "" {
		result.Locations = append(result.Locations, contracts.DirectoryLocation{Name: "Home", Path: filepath.ToSlash(home), Kind: contracts.LocationHome})
	}
	if err := ctx.Err(); err != nil {
		return contracts.DirectoryLocations{}, err
	}
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return contracts.DirectoryLocations{}, err
		}
		if root == filepath.ToSlash(home) {
			continue
		}
		if len(result.Locations) == contracts.DirectoryResultLimit {
			result.Truncated = true
			break
		}
		result.Locations = append(result.Locations, contracts.DirectoryLocation{Name: volumeName(root), Path: filepath.ToSlash(root), Kind: contracts.LocationVolume})
	}
	return result, nil
}

func volumeName(root string) string {
	if len(root) == 3 && root[1] == ':' && (root[2] == '/' || root[2] == '\\') {
		return root[:2]
	}
	trimmed := strings.TrimSuffix(filepath.ToSlash(root), "/")
	if trimmed == "" {
		return "/"
	}
	return trimmed
}

func volumeRoots() []string {
	roots := platformVolumeRoots()
	seen := make(map[string]bool, len(roots))
	unique := roots[:0]
	for _, root := range roots {
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		unique = append(unique, root)
	}
	sort.Strings(unique)
	return unique
}

func platformVolumeRoots() []string {
	if runtime.GOOS == "windows" {
		return windowsVolumeRoots()
	}
	return []string{"/"}
}
