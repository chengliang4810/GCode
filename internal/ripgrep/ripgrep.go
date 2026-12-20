package ripgrep

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const version = "15.2.0"

//go:embed LICENSE-MIT
var license []byte

func Path() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("ripgrep cache: %w", err)
	}
	return install(cache)
}

func install(cache string) (string, error) {
	if len(archive) == 0 {
		return "", fmt.Errorf("ripgrep is unavailable on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if !filepath.IsAbs(cache) || strings.ContainsRune(cache, os.PathListSeparator) {
		return "", errors.New("ripgrep needs an absolute, single-directory cache path")
	}
	directory := filepath.Join(cache, "GCode", "tools", "rg-"+version+"-"+digest[:16])
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return "", err
	}
	defer root.Close()
	name := "rg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := publish(root, "LICENSE-MIT", bytes.NewReader(license), 0600, fmt.Sprintf("%x", sha256.Sum256(license))); err != nil {
		return "", err
	}
	if valid(root, name, 0700, digest) {
		return filepath.Join(directory, name), nil
	}
	r, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return "", err
	}
	defer r.Close()
	if err := publish(root, name, r, 0700, digest); err != nil {
		return "", err
	}
	return filepath.Join(directory, name), nil
}

func valid(root *os.Root, name string, perm os.FileMode, want string) bool {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return false
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != perm {
		return false
	}
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	sum := sha256.New()
	_, err = io.Copy(sum, f)
	return err == nil && fmt.Sprintf("%x", sum.Sum(nil)) == want
}

func publish(root *os.Root, name string, source io.Reader, perm os.FileMode, want string) error {
	if valid(root, name, perm, want) {
		return nil
	}
	temp := ".stage-" + rand.Text()
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	sum := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, sum), source)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if fmt.Sprintf("%x", sum.Sum(nil)) != want {
		return fmt.Errorf("invalid embedded ripgrep %s checksum", name)
	}
	// A concurrent host may already be executing the winner.
	if err := root.Link(temp, name); err == nil || valid(root, name, perm, want) {
		return nil
	}
	if err := root.Rename(temp, name); err != nil && !valid(root, name, perm, want) {
		return err
	}
	return nil
}
