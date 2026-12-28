package storage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"gcode/internal/diagnostics"
)

type logLimits struct {
	archives, categories runtimeRetention
}

func limitsFor(state diagnostics.DiskState) logLimits {
	switch state {
	case diagnostics.DiskPaused:
		return logLimits{}
	case diagnostics.DiskLimited:
		return logLimits{
			archives:   runtimeRetention{files: 1, bytes: 8 << 20, age: 24 * time.Hour},
			categories: runtimeRetention{files: 64, bytes: 16 << 20, age: 24 * time.Hour},
		}
	default:
		return logLimits{
			archives:   runtimeLogRetention,
			categories: runtimeRetention{files: 512, bytes: 128 << 20, age: RuntimeLogMaxAge},
		}
	}
}

type logEntry struct {
	name     string
	modified time.Time
	size     int64
	remove   func() error
}

func pruneEntries(entries []logEntry, limit runtimeRetention, now time.Time, done <-chan struct{}) error {
	var total int64
	for _, entry := range entries {
		total += entry.size
	}
	slices.SortFunc(entries, func(a, b logEntry) int {
		if d := a.modified.Compare(b.modified); d != 0 {
			return d
		}
		return strings.Compare(b.name, a.name)
	})
	count := len(entries)
	var result error
	for _, entry := range entries {
		select {
		case <-done:
			return context.Canceled
		default:
		}
		if now.Sub(entry.modified) <= limit.age && count <= limit.files && total <= limit.bytes {
			break
		}
		if err := entry.remove(); err != nil && !errors.Is(err, fs.ErrNotExist) {
			result = errors.Join(result, err)
			continue
		}
		count--
		total -= entry.size
	}
	return result
}

func removeUnchanged(root *os.Root, name string, info fs.FileInfo) error {
	current, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !current.Mode().IsRegular() || !os.SameFile(info, current) ||
		current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return nil
	}
	return root.Remove(name)
}

func sessionLogOwned(root *os.Root, id string) bool {
	if strings.HasPrefix(id, "session-") {
		return true
	}
	// Bare short IDs also match ordinary names. Require the session journal.
	parent, err := OpenRealDirectory(root, "sessions")
	if err != nil {
		return false
	}
	defer parent.Close()
	session, err := OpenRealDirectory(parent, id)
	if err != nil {
		return false
	}
	defer session.Close()
	info, err := session.Lstat(SessionJournal)
	return err == nil && info.Mode().IsRegular()
}

// Only files produced by the diagnostic writers are disposable. Audit records,
// manually captured profiles and exported archives have separate lifecycles.
func pruneCategoryLogs(root *os.Root, limit runtimeRetention, now time.Time, done <-chan struct{}) error {
	logs, err := OpenRealDirectory(root, "logs")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer logs.Close()
	var entries []logEntry
	var result error
	for _, category := range []string{"session", "automation", "connection", "desktop", "model", "performance", "storage"} {
		dir, err := OpenRealDirectory(logs, category)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		defer dir.Close()
		files, err := fs.ReadDir(dir.FS(), ".")
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		for _, file := range files {
			select {
			case <-done:
				return context.Canceled
			default:
			}
			name := file.Name()
			id, ok := strings.CutSuffix(name, ".log")
			if !ok || !validDiagnosticName(id) || !file.Type().IsRegular() {
				continue
			}
			if category == "session" {
				if _, err := sessionLogName(id); err != nil || !sessionLogOwned(root, id) {
					continue
				}
			} else if id != "gcode" && (category != "automation" || !strings.HasPrefix(id, "automation-") || len(id) != len("automation-")+26) {
				continue
			}
			info, err := file.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			entries = append(entries, logEntry{
				name: category + "/" + name, modified: info.ModTime(), size: info.Size(),
				remove: func() error { return removeUnchanged(dir, name, info) },
			})
		}
	}
	return errors.Join(result, pruneEntries(entries, limit, now, done))
}

// Historical roots are visited only after a writer has used them in this host.
func (s *Store) pruneLogs(now time.Time, done <-chan struct{}) error {
	s.mu.Lock()
	active := s.location.ActiveRootID
	ids := []string{active}
	for id := range s.logVolumes {
		if id != active {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	var result error
	for _, id := range ids {
		select {
		case <-done:
			return context.Canceled
		default:
		}
		root, err := openRegisteredRuntimeRoot(s, id)
		if err != nil {
			if id == active {
				result = errors.Join(result, err)
			}
			continue
		}
		v := s.logVolume(id)
		state := s.checkLogSpace(v, root.Name(), 0, true)
		result = errors.Join(result, pruneRootLogs(root, v, state, now, done), root.Close())
	}
	return result
}

func pruneRootLogs(root *os.Root, v *logVolume, state diagnostics.DiskState, now time.Time, done <-chan struct{}) error {
	limits := limitsFor(state)
	err := pruneRuntimeDirectory(root, "logs", limits.archives, true, now, done)
	v.files.Lock()
	v.newFiles, v.logBytes = 0, 0
	err = errors.Join(err, pruneCategoryLogs(root, limits.categories, now, done))
	v.files.Unlock()
	if errors.Is(err, context.Canceled) {
		return err
	}
	v.captures.Lock()
	defer v.captures.Unlock()
	parent, openErr := OpenRealDirectory(root, modelWire)
	if errors.Is(openErr, fs.ErrNotExist) {
		return err
	}
	if openErr != nil {
		return errors.Join(err, openErr)
	}
	return errors.Join(err, pruneModelCaptures(parent, state, now, done), parent.Close())
}
