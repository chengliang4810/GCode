package workspace

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gcode/internal/contracts"
)

const editorFileLimit = 16 << 20

var (
	errFileSaveConflict   = errors.New("file changed on disk; reopen it before saving")
	errEditorFileTooLarge = errors.New("file exceeds the 16 MiB editor limit")
)

func readEditorFile(file io.Reader, size int64) ([]byte, error) {
	data, err := readBoundedWorkspaceFile(context.Background(), file, size, editorFileLimit)
	if errors.Is(err, errWorkspaceFileTooLarge) {
		return nil, errEditorFileTooLarge
	}
	return data, err
}

// Pin the parent while staging. A rename of a parent directory must not
// redirect either the replacement or cleanup to another directory.
type pendingSave struct {
	files                  *Files
	root, parent           *os.Root
	parentPath, name, temp string
	directory, original    os.FileInfo
	current                []byte
}

func (e *Files) saveEditorFile(root *os.Root, path string, data []byte, version uint64) (err error) {
	save, err := e.stageSave(root, path, data, version)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, save.close()) }()
	return save.commit()
}

func (e *Files) stageSave(root *os.Root, path string, data []byte, version uint64) (*pendingSave, error) {
	if len(data) > editorFileLimit {
		return nil, errEditorFileTooLarge
	}
	if !filepath.IsLocal(path) || (runtime.GOOS == "windows" && strings.Contains(path, ":")) {
		return nil, errors.New("file path must stay within the project")
	}
	for _, component := range strings.Split(path, string(filepath.Separator)) {
		if component == ".." {
			return nil, errors.New("file path must not contain parent traversal")
		}
	}
	parentPath, name := filepath.Dir(path), filepath.Base(path)
	if name == "." || name == ".." || strings.HasSuffix(path, string(filepath.Separator)) {
		return nil, errors.New("file path must name a regular file")
	}
	parent, err := root.OpenRoot(parentPath)
	if err != nil {
		return nil, err
	}

	save := &pendingSave{files: e, root: root, parent: parent, parentPath: parentPath, name: name}
	if err := save.write(data, version); err != nil {
		return nil, errors.Join(err, save.close())
	}
	return save, nil
}

func (s *pendingSave) write(data []byte, version uint64) error {
	var err error
	s.directory, err = s.parent.Stat(".")
	if err != nil {
		return err
	}
	s.original, s.current, err = s.files.readFileSaveSource(s.parent, s.name)
	if err != nil {
		return err
	}
	if contracts.FileVersion(s.current) != version {
		return errFileSaveConflict
	}
	name, stage, err := createFileSaveStage(s.parent)
	if err != nil {
		return err
	}
	s.temp = name
	mode := s.original.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	return writeFileSaveStage(stage, data, mode)
}

func (s *pendingSave) commit() error {
	dir, err := s.root.Stat(s.parentPath)
	if err != nil {
		return err
	}
	if !os.SameFile(s.directory, dir) {
		return errFileSaveConflict
	}
	latest, data, err := s.files.readFileSaveSource(s.parent, s.name)
	if err != nil {
		return err
	}
	if !sameFileSaveState(s.original, latest) || !bytes.Equal(s.current, data) {
		return errFileSaveConflict
	}
	if err := s.parent.Rename(s.temp, s.name); err != nil {
		return err
	}
	s.temp = ""
	return nil
}

func (s *pendingSave) close() error {
	var err error
	if s.temp != "" {
		err = s.parent.Remove(s.temp)
	}
	return errors.Join(err, s.parent.Close())
}

func createFileSaveStage(parent *os.Root) (string, *os.File, error) {
	for {
		name := ".file-save-" + rand.Text() + ".tmp"
		file, err := parent.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", nil, err
		}
		return name, file, nil
	}
}

func writeFileSaveStage(stage *os.File, data []byte, mode os.FileMode) error {
	n, err := stage.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err == nil {
		// Set permissions after writing, which can clear set-ID bits on Unix.
		err = stage.Chmod(mode)
	}
	if err == nil {
		err = stage.Sync()
	}
	return errors.Join(err, stage.Close())
}

func sameFileSaveState(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Mode() == b.Mode() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func (e *Files) readFileSaveSource(parent *os.Root, name string) (os.FileInfo, []byte, error) {
	if err := e.checkWorkspaceMutation(parent, name); err != nil {
		return nil, nil, err
	}
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errors.New("saving symbolic links is not supported")
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errors.New("file is not a regular file")
	}
	if before.Size() > editorFileLimit {
		return nil, nil, errEditorFileTooLarge
	}
	file, err := openFileSaveSource(parent, name)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !sameFileSaveState(before, opened) {
		return nil, nil, errFileSaveConflict
	}
	if err := checkFileSaveLinks(file, opened); err != nil {
		return nil, nil, err
	}
	data, err := readEditorFile(file, opened.Size())
	if err != nil {
		return nil, nil, err
	}
	after, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if err := checkFileSaveLinks(file, after); err != nil {
		return nil, nil, err
	}
	visible, err := parent.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !sameFileSaveState(opened, after) || !sameFileSaveState(after, visible) {
		return nil, nil, errFileSaveConflict
	}
	return after, data, nil
}
