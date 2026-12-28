package pinchinstall

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Locate only inspects files, using Store.ConfigDirectory() for the private cache.
// An invalid explicit choice is an error.
func Locate(directory string) (string, error) {
	a, err := release(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	app, _ := os.Executable()
	return a.locate(directory, app)
}

func (a asset) locate(directory, app string) (string, error) {
	if !absolutePath(directory) {
		return "", errors.New("pinchtab requires an absolute application directory")
	}
	if path := os.Getenv("GCODE_PINCHTAB"); path != "" {
		if !absolutePath(path) || (runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(path), ".exe")) {
			return "", errors.New("GCODE_PINCHTAB must be an absolute executable path")
		}
		dir, name := filepath.Split(path)
		root, err := os.OpenRoot(dir)
		if err != nil {
			return "", fmt.Errorf("GCODE_PINCHTAB: %w", err)
		}
		defer root.Close()
		if err := a.verify(root, name); err != nil {
			return "", fmt.Errorf("GCODE_PINCHTAB: %w", err)
		}
		return filepath.Clean(path), nil
	}
	if root, err := openCache(directory, false); err == nil {
		err = a.verify(root, executableName())
		root.Close()
		if err == nil {
			return filepath.Join(directory, cacheDir(), executableName()), nil
		}
	}
	for _, dir := range append([]string{filepath.Dir(app)}, filepath.SplitList(os.Getenv("PATH"))...) {
		if !absolutePath(dir) {
			continue
		}
		dir = filepath.Clean(dir)
		path := filepath.Join(dir, executableName())
		// The usual PATH miss should cost only one file lookup per directory.
		if _, err := os.Lstat(path); err != nil {
			continue
		}
		info, err := os.Lstat(dir)
		if err != nil || !trustedDir(info) {
			continue
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			continue
		}
		err = a.verify(root, executableName())
		root.Close()
		if err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("pinchtab %s: %w", Version, os.ErrNotExist)
}

func absolutePath(path string) bool {
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\x00\r\n") ||
		strings.Contains(filepath.ToSlash(path)+"/", "/../") {
		return false
	}
	if runtime.GOOS == "windows" {
		// Exclude network shares, device namespaces and alternate data streams.
		return len(filepath.VolumeName(path)) == 2 && path[1] == ':' && !strings.Contains(path[2:], ":")
	}
	return true
}

func trustedDir(info os.FileInfo) bool {
	return info.Mode().Type() == os.ModeDir && (runtime.GOOS == "windows" || info.Mode().Perm()&0022 == 0)
}

func openCache(directory string, create bool) (*os.Root, error) {
	directory = filepath.Clean(directory)
	info, err := os.Lstat(directory)
	if err != nil {
		return nil, err
	}
	if info.Mode().Type() != os.ModeDir {
		return nil, errors.New("invalid pinchtab application directory")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, dir := range []string{"tools", cacheDir()} {
		if create {
			if err := root.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return nil, err
			}
		}
		info, err := root.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !trustedDir(info) {
			return nil, fmt.Errorf("invalid pinchtab cache directory %s", dir)
		}
	}
	return root.OpenRoot(cacheDir())
}

func (a asset) verify(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	mode := info.Mode()
	if !mode.IsRegular() || mode&(os.ModeSetuid|os.ModeSetgid) != 0 ||
		(runtime.GOOS != "windows" && (mode.Perm()&0111 == 0 || mode.Perm()&0022 != 0)) {
		return errors.New("invalid pinchtab executable permissions or file type")
	}
	if info.Size() != a.size {
		return errors.New("invalid pinchtab size")
	}
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("pinchtab executable changed while opening")
	}
	return a.checksum(io.Discard, file)
}

func (a asset) checksum(dst io.Writer, src io.Reader) error {
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(src, a.size+1))
	if err != nil {
		return err
	}
	if n != a.size || fmt.Sprintf("%x", hash.Sum(nil)) != a.digest {
		return fmt.Errorf("invalid size or SHA-256 for %s", a.name)
	}
	return nil
}
