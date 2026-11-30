package plugins

import (
	"context"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// PruneUnused removes unreachable published trees. Versions may be collected
// only by a host that owns the config lock before any session can use bundles.
// Live updates retain versions until that next exclusive startup boundary.
func (m *Manager) PruneUnused(ctx context.Context, versions bool) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.pruneUnused(ctx, versions)
}

func (m *Manager) pruneUnused(ctx context.Context, versions bool) error {
	keep := make(map[string]bool)
	for _, catalog := range m.data.Catalogs {
		keep[filepath.Clean(catalog.Root)] = true
	}
	for _, install := range m.data.Installations {
		keep[filepath.Clean(install.Path)] = true
	}
	categories := []string{"catalogs"}
	if versions {
		categories = append(categories, "versions")
	}
	var result error
	for _, category := range categories {
		directory := filepath.Join(m.root, category)
		root, err := os.OpenRoot(directory)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		entries, err := fs.ReadDir(root.FS(), ".")
		if err == nil {
			for _, entry := range entries {
				if err := ctx.Err(); err != nil {
					_ = root.Close()
					return errors.Join(result, err)
				}
				name := entry.Name()
				// publish creates exactly 16 random bytes encoded as lowercase hex.
				decoded, decodeErr := hex.DecodeString(name)
				if decodeErr != nil || len(decoded) != 16 || hex.EncodeToString(decoded) != name {
					continue
				}
				target := filepath.Join(directory, name)
				if filepath.Dir(target) != directory || keep[target] {
					continue
				}
				info, statErr := root.Lstat(name)
				if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					continue
				}
				if err := root.RemoveAll(name); err != nil {
					result = errors.Join(result, err)
				}
			}
		} else {
			result = errors.Join(result, err)
		}
		_ = root.Close()
	}
	return result
}
