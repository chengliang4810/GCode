package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"gcode/internal/contracts"
)

func (l *link) cachedProjectFile(ctx context.Context, cachePath string, request contracts.ProjectPathRequest) (hostFileVersion, error) {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return hostFileVersion{}, fail("Not connected to a host.")
	}
	cached, _ := loadHostFileVersion(cachePath)
	result, err := client.DownloadProjectFile(ctx, request, cached.ETag)
	if err != nil {
		return hostFileVersion{}, err
	}
	if result.NotModified {
		if cached.ETag == "" {
			return hostFileVersion{}, errors.New("host returned no file version")
		}
		return cached, nil
	}
	version := hostFileVersion{ETag: result.ETag, Body: result.Data}
	if cachePath != "" {
		_ = storeHostFileVersion(cachePath, version)
	}
	return version, nil
}

// A cached version is kept in one file so a failed download cannot pair an
// older body with a newer validator.
const maxCachedHostFile = 16 << 20

type hostFileVersion struct {
	ETag        string
	ContentType string
	Body        []byte
}

func hostFileCachePath(root, host, project, path string) string {
	key, _ := json.Marshal([3]string{host, project, path})
	sum := sha256.Sum256(key)
	return filepath.Join(root, hex.EncodeToString(sum[:]))
}

func loadHostFileVersion(path string) (hostFileVersion, error) {
	f, err := os.Open(path)
	if err != nil {
		return hostFileVersion{}, err
	}
	defer f.Close()
	var version hostFileVersion
	err = json.NewDecoder(io.LimitReader(f, 2*maxCachedHostFile)).Decode(&version)
	if err != nil {
		return hostFileVersion{}, err
	}
	if version.ETag == "" || len(version.Body) > maxCachedHostFile {
		return hostFileVersion{}, errors.New("invalid cached host file")
	}
	return version, nil
}

func storeHostFileVersion(path string, version hostFileVersion) error {
	if version.ETag == "" || len(version.Body) > maxCachedHostFile {
		return errors.New("host file exceeds cache limits or has no validator")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(version)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
