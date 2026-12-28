package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/filepreview"
)

type ChangeResult struct {
	File                      contracts.File
	RenamedTo                 string
	Updated, Removed, Refresh bool
}

func renameTarget(file contracts.File, name string) string {
	return filepath.Join(filepath.Dir(filepath.FromSlash(file.Path)), name)
}

// A loaded editor survives an external deletion and a subsequent scan. Its
// path must stay reserved even when Lstat on the destination finds nothing.
func CheckRenameDestination(files []contracts.File, source contracts.File, name string) error {
	target := renameTarget(source, name)
	for _, f := range files {
		if f.ProjectID == source.ProjectID && pathContains(target, filepath.FromSlash(f.Path)) {
			return errors.New("destination already exists")
		}
	}
	return nil
}

func (e *Files) Change(command contracts.ChangeFile, project contracts.Project, file contracts.File, exists bool) (ChangeResult, error) {
	result := ChangeResult{}
	root, err := os.OpenRoot(project.Path)
	if err != nil {
		return result, err
	}
	defer root.Close()
	switch command.Action {
	case contracts.FileOpen:
		if !exists || file.Kind == "directory" {
			return result, errors.New("file not found")
		}
		f, size, err := e.OpenFile(root, filepath.FromSlash(file.Path))
		if err != nil {
			return result, err
		}
		data, readErr := readEditorFile(f, size)
		_ = f.Close()
		if readErr != nil {
			return result, readErr
		}
		if filepreview.Builtin(file.Name) || filepreview.External(file.Name, data) {
			file.Kind, file.Content, file.Loaded = contracts.FileExternal, "", true
			if filepreview.Builtin(file.Name) {
				file.Kind = contracts.FilePreview
			}
			result.File, result.Updated = file, true
			return result, nil
		}
		file.Content = string(data)
		file.Version = contracts.FileVersion(data)
		file.Loaded = true
		result.File, result.Updated = file, true
		return result, nil
	case contracts.FileSave:
		if !exists {
			return result, errors.New("file not found")
		}
		name := filepath.FromSlash(file.Path)
		if err := e.saveEditorFile(root, name, []byte(command.Text), command.Version); err != nil {
			return result, err
		}
		file.Content = command.Text
		file.Version = contracts.FileVersion([]byte(command.Text))
		file.Loaded = true
		result.File, result.Updated = file, true
		return result, nil
	case contracts.FileCreate:
		if command.Path == "" {
			return result, errors.New("file path is required")
		}
		name := filepath.FromSlash(command.Path)
		if err := e.checkWorkspaceMutation(root, name); err != nil {
			return result, err
		}
		if command.Enabled {
			if err := root.Mkdir(name, 0755); err != nil {
				return result, err
			}
			result.Refresh = true
			return result, nil
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return result, err
		}
		if _, err = f.WriteString(command.Text); err != nil {
			_ = f.Close()
			return result, err
		}
		if err = f.Close(); err != nil {
			return result, err
		}
	case contracts.FileRename:
		if !exists || command.Name == "" {
			return result, errors.New("file and new name are required")
		}
		name := filepath.FromSlash(file.Path)
		target := renameTarget(file, command.Name)
		for _, path := range []string{name, target} {
			if err := e.checkWorkspaceMutation(root, path); err != nil {
				return result, err
			}
		}
		if _, err = root.Lstat(target); err == nil {
			return result, errors.New("destination already exists")
		} else if !errors.Is(err, fs.ErrNotExist) {
			return result, err
		}
		if err = root.Rename(name, target); err != nil {
			return result, err
		}
		result.RenamedTo = filepath.ToSlash(target)
	case contracts.FileDelete:
		if !exists {
			return result, errors.New("file not found")
		}
		name := filepath.FromSlash(file.Path)
		if err := e.checkWorkspaceMutation(root, name); err != nil {
			return result, err
		}
		if err = root.Remove(name); err != nil {
			return result, err
		}
		result.Removed = true
	default:
		return result, fmt.Errorf("unknown file operation %d", command.Action)
	}
	result.Refresh = true
	return result, nil
}

var ErrCredentialMutation = errors.New("application credential paths cannot be changed by workspace commands")

func (e *Files) checkWorkspaceMutation(root *os.Root, name string) error {
	if !filepath.IsLocal(name) || (runtime.GOOS == "windows" && strings.Contains(name, ":")) {
		return errors.New("file path must stay within the project")
	}
	parent, err := filepath.EvalSymlinks(filepath.Join(root.Name(), filepath.Dir(name)))
	if err != nil {
		return err
	}
	absolute := filepath.Join(parent, filepath.Base(name))
	if projectCredential(absolute) {
		return ErrCredentialMutation
	}

	info, err := root.Lstat(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if info != nil && e.IsCredential(info) {
		return ErrCredentialMutation
	}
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
		return ErrCredentialMutation
	}
	return nil
}

func pathContains(parent, candidate string) bool {
	relative, err := filepath.Rel(parent, candidate)
	return err == nil && filepath.IsLocal(relative)
}
