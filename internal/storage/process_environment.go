package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ProcessEnvironment routes child scratch to its owning data root.
// Process-owned directories are never swept while background work can own them.
func (s *Store) ProcessEnvironment(rootID, ownerID string) (map[string]string, error) {
	if ownerID == "" || len(ownerID) > 100 || strings.Trim(ownerID, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != "" {
		return nil, errors.New("invalid process temporary directory owner")
	}
	directory, err := s.Resolve(rootID)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	env, err := processEnvironmentAt(root, directory, ownerID)
	if errors.Is(err, os.ErrNotExist) {
		return processEnvironmentAt(root, directory, ownerID)
	}
	return env, err
}

func processEnvironmentAt(root *os.Root, directory, ownerID string) (map[string]string, error) {
	relative := ""
	for _, component := range []string{"tmp", "processes", ownerID} {
		relative = filepath.Join(relative, component)
		if err := root.Mkdir(relative, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		info, err := root.Lstat(relative)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("process temporary directory must not use symbolic links")
		}
	}
	// 正斜杠同时适用于 Windows 本机进程与 Git Bash，不改变宿主全局环境。
	path := filepath.ToSlash(filepath.Join(directory, relative))
	return map[string]string{"TEMP": path, "TMP": path, "TMPDIR": path}, nil
}
