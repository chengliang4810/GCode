package agent

import (
	"crypto/sha256"
	"errors"
	"runtime"
	"strings"
	"sync"
)

type fileVersions struct {
	mu    sync.Mutex
	files map[string]fileVersion
}

type fileVersion struct {
	digest [sha256.Size]byte
	full   bool
	pages  []lineRange
}

type lineRange struct{ start, end int }

func versionKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func (v *fileVersions) record(path string, digest [sha256.Size]byte, start, shown, total int) {
	if shown == 0 {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.files == nil {
		v.files = make(map[string]fileVersion)
	}
	key := versionKey(path)
	prior := v.files[key]
	if prior.digest != digest {
		prior = fileVersion{digest: digest}
	}
	if prior.full {
		return
	}
	// Pages can arrive out of order from concurrent reads.
	span := lineRange{start, start + shown - 1}
	keep := prior.pages[:0]
	for _, p := range prior.pages {
		if p.end+1 < span.start || span.end+1 < p.start {
			keep = append(keep, p)
			continue
		}
		span.start = min(span.start, p.start)
		span.end = max(span.end, p.end)
	}
	prior.full = span.start == 1 && span.end >= total
	if prior.full {
		prior.pages = nil
	} else {
		prior.pages = append(keep, span)
	}
	v.files[key] = prior
}

func (v *fileVersions) forget(path string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.files, versionKey(path))
}

func (v *fileVersions) check(key string, exists bool, original string, overwrite bool) (bool, error) {
	v.mu.Lock()
	prior, ok := v.files[key]
	v.mu.Unlock()
	if !exists && !ok {
		return true, nil
	}
	if !ok {
		return false, errors.New("read the existing file before modifying it")
	}
	if !exists || prior.digest != sha256.Sum256([]byte(original)) {
		return false, errors.New("file changed since last read; read it again before modifying it")
	}
	if overwrite && !prior.full {
		return false, errors.New("read the entire file before overwriting it; use edit for targeted changes")
	}
	return prior.full, nil
}

func (v *fileVersions) updated(key, content string, full bool) {
	digest := sha256.Sum256([]byte(content))
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.files == nil {
		v.files = make(map[string]fileVersion)
	}
	v.files[key] = fileVersion{digest: digest, full: full}
}
