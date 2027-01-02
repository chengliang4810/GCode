package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"sync"
	"time"
)

const (
	// One active 8 MiB log plus archived logs fit the total count/byte bounds.
	RuntimeLogMaxFileBytes     = 8 << 20
	RuntimeLogMaxFiles         = 8
	RuntimeLogMaxBytes         = 64 << 20
	RuntimeLogMaxAge           = 14 * 24 * time.Hour
	RuntimeMaintenanceInterval = 15 * time.Minute

	runtimeCacheDirectory = "cache/gcode"
	runtimeTempDirectory  = "tmp/gcode"
)

type runtimeRetention struct {
	files int
	bytes int64
	age   time.Duration
}

var (
	// Windows may report a delete-pending archive as AccessDenied to a second
	// scanner. Serialize the bounded archive catalogs, rather than treating real
	// permission errors as a successful cleanup.
	runtimeLogPruneMu   sync.Mutex
	runtimeLogRetention = runtimeRetention{
		files: RuntimeLogMaxFiles - 1,
		bytes: RuntimeLogMaxBytes - RuntimeLogMaxFileBytes,
		age:   RuntimeLogMaxAge,
	}
	runtimeCacheRetention = runtimeRetention{files: 1024, bytes: 512 << 20, age: 30 * 24 * time.Hour}
	runtimeTempRetention  = runtimeRetention{files: 256, bytes: 128 << 20, age: 24 * time.Hour}
)

// PrepareRuntime creates application-owned runtime directories only after the
// active registered root has been resolved. It never recreates a missing root.
func PrepareRuntime(store *Store) error {
	root, _, err := openRuntimeRoot(store)
	if err != nil {
		return err
	}
	if err = prepareRuntime(root); err == nil {
		err = ensureRuntimeDirectories(root, "workspaces", "uploads", "sessions")
	}
	return errors.Join(err, root.Close())
}

// OpenPerformanceDirectory opens the app-owned diagnostics directory under the
// verified active runtime root. The caller owns the returned handle.
func OpenPerformanceDirectory(store *Store) (*os.Root, error) {
	root, _, err := openRuntimeRoot(store)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return openRuntimeDirectory(root, "logs/performance")
}

func prepareRuntime(root *os.Root) error {
	return ensureRuntimeDirectories(root, "logs", runtimeCacheDirectory, runtimeTempDirectory, "browser", "downloads")
}

func ensureRuntimeDirectories(root *os.Root, names ...string) error {
	for _, name := range names {
		if err := ensureRuntimeDirectory(root, name); err != nil {
			return fmt.Errorf("prepare runtime %s: %w", name, err)
		}
	}
	return nil
}

func openRuntimeRoot(store *Store) (*os.Root, string, error) {
	if store == nil {
		return nil, "", errors.New("runtime storage is not configured")
	}
	id := store.ActiveRootID()
	root, err := openRegisteredRuntimeRoot(store, id)
	return root, id, err
}

func openRegisteredRuntimeRoot(store *Store, id string) (*os.Root, error) {
	directory, err := store.Resolve(id)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	data, err := root.ReadFile(rootMarkerFile)
	var marker rootMarker
	if err == nil {
		err = decodeJSON(data, &marker)
	}
	if err == nil && (marker.Version != rootVersion || marker.ID != id) {
		err = errors.New("runtime root identity changed")
	}
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	return root, nil
}

func ensureRuntimeDirectory(root *os.Root, name string) error {
	current := ""
	for _, part := range strings.Split(name, "/") {
		current = path.Join(current, part)
		info, err := root.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			if err = MkdirRoot(root, current, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			info, err = root.Lstat(current)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("runtime directory must be a real directory: %s", current)
		}
	}
	return nil
}

func openRuntimeDirectory(root *os.Root, name string) (*os.Root, error) {
	if err := ensureRuntimeDirectory(root, name); err != nil {
		return nil, err
	}
	return OpenRealDirectory(root, name)
}

// PruneRuntime retains only bounded application-owned logs, cache and temporary
// files. Browser profiles, sessions, workspaces and worktrees are never visited.
// Cache and temporary files must live in their dedicated gcode namespaces.
func PruneRuntime(store *Store) error {
	return pruneRuntime(store, time.Now(), nil)
}

func pruneRuntime(store *Store, now time.Time, done <-chan struct{}) error {
	if store == nil {
		return errors.New("runtime storage is not configured")
	}
	result := store.pruneLogs(now, done)
	root, _, err := openRuntimeRoot(store)
	if err != nil {
		return errors.Join(result, err)
	}
	defer root.Close()
	if err = prepareRuntime(root); err != nil {
		return errors.Join(result, err)
	}
	for _, target := range []struct {
		directory string
		retention runtimeRetention
	}{
		{runtimeCacheDirectory, runtimeCacheRetention},
		{runtimeTempDirectory, runtimeTempRetention},
	} {
		if err := pruneRuntimeDirectory(root, target.directory, target.retention, false, now, done); err != nil {
			result = errors.Join(result, fmt.Errorf("prune runtime %s: %w", target.directory, err))
		}
	}
	return result
}

func isRuntimeLog(name string) bool {
	return strings.HasPrefix(name, "gcode-") && strings.HasSuffix(name, ".log")
}

func pruneRuntimeDirectory(
	root *os.Root,
	directory string,
	retention runtimeRetention,
	logs bool,
	now time.Time,
	done <-chan struct{},
) error {
	if logs {
		runtimeLogPruneMu.Lock()
		defer runtimeLogPruneMu.Unlock()
	}
	owned, err := OpenRealDirectory(root, directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer owned.Close()
	var files []logEntry
	err = fs.WalkDir(owned.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		select {
		case <-done:
			return context.Canceled
		default:
		}
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			if logs && name != "." {
				return fs.SkipDir
			}
			return nil
		}
		if logs && !isRuntimeLog(name) {
			return nil
		}
		// WalkDir does not follow links. Do not remove links or special files,
		// even when their target/name looks like an application cache or log.
		info, err := entry.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		files = append(files, logEntry{
			name: name, modified: info.ModTime(), size: info.Size(),
			remove: func() error { return removeUnchanged(owned, name, info) },
		})
		return nil
	})
	if err != nil {
		return err
	}
	return pruneEntries(files, retention, now, done)
}

// StartRuntimeMaintenance prunes on startup, every 15 minutes and on log pressure.
// The caller owns ctx and must consume errors until the channel closes.
// Cancellation stops pending error delivery and directory traversal.
func StartRuntimeMaintenance(ctx context.Context, store *Store) <-chan error {
	failures := make(chan error)
	go func() {
		defer close(failures)
		if store == nil {
			select {
			case failures <- errors.New("runtime storage is not configured"):
			case <-ctx.Done():
			}
			return
		}
		ticker := time.NewTicker(RuntimeMaintenanceInterval)
		defer ticker.Stop()
		logsOnly := false
		for ctx.Err() == nil {
			var err error
			if logsOnly {
				err = store.pruneLogs(time.Now(), ctx.Done())
			} else {
				err = pruneRuntime(store, time.Now(), ctx.Done())
			}
			if err != nil && ctx.Err() == nil {
				select {
				case failures <- err:
				case <-ctx.Done():
					return
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				logsOnly = false
			case <-store.logMaintenance:
				logsOnly = true
			}
		}
	}()
	return failures
}
