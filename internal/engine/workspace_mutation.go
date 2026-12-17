package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var errWorkspaceCredentialMutation = errors.New("application credential paths cannot be changed by workspace commands")

func (e *Engine) checkWorkspaceMutation(root *os.Root, name string) error {
	if !filepath.IsLocal(name) || (runtime.GOOS == "windows" && strings.Contains(name, ":")) {
		return errors.New("file path must stay within the project")
	}
	parent, err := filepath.EvalSymlinks(filepath.Join(root.Name(), filepath.Dir(name)))
	if err != nil {
		return err
	}
	absolute := filepath.Join(parent, filepath.Base(name))
	info, err := root.Lstat(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if info != nil && e.workspaceFileCredential(info) {
		return errWorkspaceCredentialMutation
	}
	// Paths are reserved even while no credential file exists. Moving a parent
	// directory would also move the credentials or change where they are saved.
	if e.anyCredentialPath(func(candidate string) bool {
		if pathContains(absolute, candidate) {
			return true
		}
		for dir := filepath.Dir(candidate); ; dir = filepath.Dir(dir) {
			if resolved, err := filepath.EvalSymlinks(dir); err == nil {
				suffix, relErr := filepath.Rel(dir, candidate)
				return relErr == nil && pathContains(absolute, filepath.Join(resolved, suffix))
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
		return false
	}) {
		return errWorkspaceCredentialMutation
	}
	return nil
}

func pathContains(parent, candidate string) bool {
	relative, err := filepath.Rel(parent, candidate)
	return err == nil && filepath.IsLocal(relative)
}
