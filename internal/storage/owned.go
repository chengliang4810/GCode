package storage

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"
)

func NewShortID() string { return strings.ToLower(rand.Text())[:12] }

func OpenRealDirectory(parent *os.Root, name string) (*os.Root, error) {
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("owned data directory must not be a link: %s", name)
	}
	folder, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	file, err := folder.Open(".")
	if err == nil {
		var opened os.FileInfo
		opened, err = file.Stat()
		_ = file.Close()
		if err == nil && !os.SameFile(before, opened) {
			err = errors.New("owned data directory changed while opening")
		}
	}
	if err == nil {
		var after os.FileInfo
		after, err = parent.Lstat(name)
		if err == nil && (!after.IsDir() || after.Mode()&os.ModeSymlink != 0 || !os.SameFile(before, after)) {
			err = errors.New("owned data directory changed while opening")
		}
	}
	if err != nil {
		_ = folder.Close()
		return nil, err
	}
	return folder, nil
}

func ValidShortID(value string) bool {
	if len(value) != 12 {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

const (
	IndexFile      = "index.json"
	StatisticsFile = "statistics.json"
)
