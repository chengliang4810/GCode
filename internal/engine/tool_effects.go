package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// These helpers describe tool effects that the goal checkpoint verifies against
// the file system. They intentionally stay independent of any execution mode.
func contentDigest(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:])
}

func readOnlyTool(name string) bool {
	switch name {
	case "Read", "ListDirectory", "Glob", "Grep":
		return true
	default:
		return false
	}
}

func fileDigest(cwd, path string) (string, error) {
	relative, err := filepath.Rel(cwd, path)
	if err != nil || !filepath.IsLocal(relative) {
		return "", errors.New("file is outside the workspace")
	}
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Stat(relative)
	if errors.Is(err, os.ErrNotExist) {
		return "missing", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return "", errors.New("file version requires a regular file no larger than 32 MiB")
	}
	file, err := root.Open(relative)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	size, err := io.Copy(digest, io.LimitReader(file, (32<<20)+1))
	if err != nil {
		return "", err
	}
	if size > 32<<20 {
		return "", errors.New("file grew while checking its version")
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

type toolFileInput struct {
	FilePath   string  `json:"file_path"`
	Path       string  `json:"path"`
	Content    *string `json:"content"`
	Background bool    `json:"run_in_background"`
}

func toolFilePath(cwd string, input toolFileInput) string {
	path := input.FilePath
	if path == "" {
		path = input.Path
	}
	if path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	return path
}
