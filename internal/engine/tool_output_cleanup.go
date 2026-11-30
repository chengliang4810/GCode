package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
)

// Called after explicit conversation deletion commits. Unknown entries and
// links remain untouched; empty owned directories can then be removed.
func (e *Engine) removeSessionToolOutputs(session contracts.Session, inherited []string) {
	// Forks keep OutputFile references to their source conversation. Preserve
	// them until the last surviving history is explicitly deleted as well.
	e.mu.Lock()
	keep := make(map[string]bool)
	for _, current := range e.state.Sessions {
		disk, err := e.sessionDiskForCleanupLocked(current)
		if err != nil {
			e.mu.Unlock()
			return
		}
		for _, path := range toolOutputFiles(disk) {
			keep[filepath.Clean(path)] = true
		}
	}
	e.mu.Unlock()
	for _, path := range inherited {
		e.removeUnreferencedToolOutput(path, keep)
	}
	directory, err := e.storage.Resolve(session.StorageRootID)
	if err != nil {
		return
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return
	}
	defer root.Close()
	folder, err := openSessionDirectory(root, session.ID)
	if err != nil {
		return
	}
	defer folder.Close()
	results, err := openRealDirectory(folder, "tool-results")
	if err != nil {
		return
	}
	files, err := fs.ReadDir(results.FS(), ".")
	if err == nil {
		for _, file := range files {
			if keep[filepath.Join(directory, "sessions", session.ID, "tool-results", file.Name())] {
				continue
			}
			info, statErr := results.Lstat(file.Name())
			if statErr != nil || !info.Mode().IsRegular() {
				continue
			}
			name := file.Name()
			owned := validStreamOutputName(name)
			if hash, ok := strings.CutSuffix(name, ".txt"); ok && validRecordHash(hash) {
				input, openErr := results.Open(name)
				if openErr != nil {
					continue
				}
				digest := sha256.New()
				_, readErr := io.Copy(digest, input)
				_ = input.Close()
				owned = readErr == nil && hex.EncodeToString(digest.Sum(nil)) == hash
			}
			if owned {
				_ = results.Remove(name)
			}
		}
	}
	_ = results.Close()
	_ = folder.Remove("tool-results")
}

func toolOutputFiles(disk sessionDisk) []string {
	data, err := json.Marshal(disk)
	if err != nil {
		return nil
	}
	var value any
	if json.Unmarshal(data, &value) != nil {
		return nil
	}
	var paths []string
	var visit func(any)
	visit = func(v any) {
		switch typed := v.(type) {
		case map[string]any:
			for key, child := range typed {
				if key == "outputFile" {
					if path, ok := child.(string); ok && path != "" {
						paths = append(paths, path)
					}
				}
				visit(child)
			}
		case []any:
			for _, child := range typed {
				visit(child)
			}
		}
	}
	visit(value)
	return paths
}

func (e *Engine) removeUnreferencedToolOutput(path string, keep map[string]bool) {
	path = filepath.Clean(path)
	if keep[path] {
		return
	}
	for _, registered := range e.storage.Roots() {
		relative, err := filepath.Rel(registered.Directory, path)
		if err != nil {
			continue
		}
		parts := strings.Split(filepath.ToSlash(relative), "/")
		if len(parts) != 4 || parts[0] != "sessions" || !validSessionDirectoryID(parts[1]) || parts[2] != "tool-results" {
			continue
		}
		directory, err := e.storage.Resolve(registered.ID)
		if err != nil {
			return
		}
		root, err := os.OpenRoot(directory)
		if err != nil {
			return
		}
		folder, err := openSessionDirectory(root, parts[1])
		if err != nil {
			_ = root.Close()
			return
		}
		results, err := openRealDirectory(folder, "tool-results")
		if err == nil {
			name := parts[3]
			info, err := results.Lstat(name)
			if err == nil && info.Mode().IsRegular() {
				owned := validStreamOutputName(name)
				if hash, ok := strings.CutSuffix(name, ".txt"); ok && validRecordHash(hash) {
					if file, err := results.Open(name); err == nil {
						digest := sha256.New()
						_, readErr := io.Copy(digest, file)
						_ = file.Close()
						owned = readErr == nil && hex.EncodeToString(digest.Sum(nil)) == hash
					}
				}
				if owned {
					_ = results.Remove(name)
				}
			}
			_ = results.Close()
			_ = folder.Remove("tool-results")
		}
		_ = folder.Close()
		_ = root.Remove(filepath.Join("sessions", parts[1]))
		_ = root.Close()
		return
	}
}

func validStreamOutputName(name string) bool {
	token, ok := strings.CutPrefix(name, "stream-")
	if !ok {
		return false
	}
	token, ok = strings.CutSuffix(token, ".txt")
	if !ok || len(token) != 26 {
		return false
	}
	return strings.IndexFunc(token, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '2' && r <= '7') }) < 0
}
