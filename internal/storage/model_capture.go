package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"gcode/internal/diagnostics"
)

const modelWire = "model-wire"

// Only completed attempts become visible. The same per-root lock covers
// publication and pruning, never the HTTP request or response stream.
func (s *Store) SaveModelCapture(c diagnostics.Capture) (err error) {
	if !validDiagnosticName(c.RequestID) || c.Attempt < 1 {
		return errors.New("invalid model request ID or attempt")
	}
	root, id, err := openRuntimeRoot(s)
	if err != nil {
		return err
	}
	defer root.Close()
	v := s.logVolume(id)
	v.captures.Lock()
	defer v.captures.Unlock()
	size := len(c.Request) + len(c.Response) + len(c.Metadata)
	state := s.checkLogSpace(v, root.Name(), size, true)
	if !canLog(state) {
		return nil
	}
	defer func() { err = s.logWriteError(v, err) }()
	parent, err := openRuntimeDirectory(root, modelWire)
	if err != nil {
		return err
	}
	defer parent.Close()
	info, err := parent.Stat(".")
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return errors.New("capture directory must be private (0700)")
	}
	return writeModelCapture(parent, c)
}

func writeModelCapture(parent *os.Root, c diagnostics.Capture) (err error) {
	name := fmt.Sprintf("call-%s-%03d-%s", c.RequestID, c.Attempt, rand.Text())
	pending := ".pending-" + name
	if err = parent.Mkdir(pending, 0700); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, removeCapture(parent, pending))
		}
	}()
	if err = protectWireCaptureDirectory(filepath.Join(parent.Name(), pending)); err != nil {
		return err
	}
	dir, err := OpenRealDirectory(parent, pending)
	if err != nil {
		return err
	}
	for _, file := range []struct {
		name string
		data []byte
	}{
		{"request.json", c.Request}, {"response.body", c.Response}, {"metadata.json", c.Metadata},
	} {
		if file.name == "response.body" && file.data == nil {
			continue
		}
		f, openErr := dir.OpenFile(file.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if openErr != nil {
			return errors.Join(openErr, dir.Close())
		}
		n, writeErr := f.Write(file.data)
		if writeErr == nil && n != len(file.data) {
			writeErr = io.ErrShortWrite
		}
		if err = errors.Join(writeErr, f.Close()); err != nil {
			return errors.Join(err, dir.Close())
		}
	}
	if err = dir.Close(); err != nil {
		return err
	}
	// Some file systems timestamp implicit directory updates at the last
	// kernel tick. Stamp publication explicitly for paging and expiration.
	finished := time.Now()
	if err := parent.Chtimes(pending, finished, finished); err != nil {
		return err
	}
	return parent.Rename(pending, name)
}

func captureFiles(dir *os.Root) ([]fs.FileInfo, bool, error) {
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil, false, err
	}
	files := make([]fs.FileInfo, 0, len(entries))
	for _, entry := range entries {
		switch entry.Name() {
		case "request.json", "response.body", "metadata.json":
		default:
			return nil, false, nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil, false, err
		}
		if !info.Mode().IsRegular() {
			return nil, false, nil
		}
		files = append(files, info)
	}
	return files, true, nil
}

func removeCapture(parent *os.Root, name string) error {
	dir, err := OpenRealDirectory(parent, name)
	if err != nil {
		return err
	}
	files, owned, err := captureFiles(dir)
	if err != nil || !owned {
		return errors.Join(err, dir.Close())
	}
	for _, file := range files {
		if err := removeUnchanged(dir, file.Name(), file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return errors.Join(err, dir.Close())
		}
	}
	if err := dir.Close(); err != nil {
		return err
	}
	return parent.Remove(name)
}

// Expiration uses completion time. Normal maintenance never opens a live
// request directory or reads its payload. Only disk pressure can shorten the
// window, and only until the reserved space is available again.
func pruneModelCaptures(parent *os.Root, state diagnostics.DiskState, now time.Time, done <-chan struct{}) error {
	items, err := fs.ReadDir(parent.FS(), ".")
	if err != nil {
		return err
	}
	cutoff := now.Add(-diagnostics.CaptureRetention)
	needSpace := func() bool {
		free, err := availableLogBytes(parent.Name())
		return err == nil && free < resumeLogSpace
	}
	reclaim := (state == diagnostics.DiskLimited || state == diagnostics.DiskPaused) && needSpace()
	var candidates []fs.FileInfo
	var result error
	remove := func(info fs.FileInfo) error {
		current, err := parent.Lstat(info.Name())
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !current.IsDir() || !os.SameFile(info, current) || !current.ModTime().Equal(info.ModTime()) {
			return err
		}
		return removeCapture(parent, info.Name())
	}
	for _, item := range items {
		select {
		case <-done:
			return context.Canceled
		default:
		}
		key, pending := strings.CutPrefix(item.Name(), ".pending-")
		if !item.IsDir() || !strings.HasPrefix(key, "call-") || !validDiagnosticName(key) {
			continue
		}
		// On Windows a directory listing can predate the last write inside
		// the directory. Use the same metadata source as the removal check.
		info, err := parent.Lstat(item.Name())
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		if !info.IsDir() {
			continue
		}
		if pending || !info.ModTime().After(cutoff) {
			result = errors.Join(result, remove(info))
		} else if reclaim {
			candidates = append(candidates, info)
		}
	}
	slices.SortFunc(candidates, func(a, b fs.FileInfo) int {
		if d := a.ModTime().Compare(b.ModTime()); d != 0 {
			return d
		}
		return strings.Compare(b.Name(), a.Name())
	})
	for _, info := range candidates {
		select {
		case <-done:
			return context.Canceled
		default:
		}
		if !needSpace() {
			break
		}
		result = errors.Join(result, remove(info))
	}
	return result
}
