package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
)

func (e *Files) CreateDirectory(ctx context.Context, request contracts.DirectoryCreateRequest) (contracts.DirectoryListing, error) {
	return runDirectoryQuery(ctx, &hostDirectoryBrowser, request.DeviceID, func(ctx context.Context) (contracts.DirectoryListing, error) {
		return createDirectoryAt(ctx, request)
	})
}

func createDirectoryAt(ctx context.Context, request contracts.DirectoryCreateRequest) (contracts.DirectoryListing, error) {
	name, err := directoryName(request.Name)
	if err != nil {
		return contracts.DirectoryListing{}, err
	}
	parent, err := resolveDirectory(request.Parent)
	if err != nil {
		return contracts.DirectoryListing{}, err
	}
	target := filepath.Join(parent, name)
	if err := ctx.Err(); err != nil {
		return contracts.DirectoryListing{}, err
	}
	if err := os.Mkdir(target, 0755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return contracts.DirectoryListing{}, errors.New("a folder with this name already exists")
		}
		return contracts.DirectoryListing{}, err
	}
	return readDirectories(ctx, target, contracts.DirectoryScanLimit)
}

func resolveDirectory(path string) (string, error) {
	if path == "" || path == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if home == "" {
			return "", errors.New("the home folder is unavailable")
		}
		return filepath.Clean(home), nil
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("the parent folder is not a folder")
	}
	return absolute, nil
}

func directoryName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	switch {
	case trimmed == "", trimmed == ".", trimmed == "..":
		return "", errors.New("enter a folder name")
	case strings.ContainsAny(trimmed, `/\`):
		return "", errors.New("a folder name cannot contain a path separator")
	case strings.ContainsRune(trimmed, 0):
		return "", errors.New("a folder name cannot contain a null byte")
	case len(trimmed) > 255:
		return "", errors.New("the folder name is too long")
	}
	return trimmed, nil
}
