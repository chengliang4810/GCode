package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Engine) ownedSessionToolOutputs(session contracts.Session) []string {
	directory, err := e.storage.Resolve(session.StorageRootID)
	if err != nil {
		return nil
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil
	}
	defer root.Close()
	folder, err := openSessionDirectory(root, session.ID)
	if err != nil {
		return nil
	}
	defer folder.Close()
	results, err := openRealDirectory(folder, "tool-results")
	if err != nil {
		return nil
	}
	files, err := fs.ReadDir(results.FS(), ".")
	_ = results.Close()
	if err != nil {
		return nil
	}
	var paths []string
	for _, file := range files {
		name := file.Name()
		if file.Type().IsRegular() && validToolOutputName(name) {
			paths = append(paths, filepath.Join(directory, "sessions", session.ID, "tool-results", name))
		}
	}
	_ = folder.Remove("tool-results") // only removes an empty directory
	return paths
}

func toolOutputFiles(disk sessionDisk) []string {
	var paths map[string]struct{}
	add := func(path string) {
		if path != "" {
			if paths == nil {
				paths = make(map[string]struct{})
			}
			paths[filepath.Clean(path)] = struct{}{}
		}
	}
	addMessages := func(messages []model.Message) {
		for _, message := range messages {
			add(message.OutputFile)
		}
	}
	addMessages(disk.History)
	addMessages(disk.Context)
	for _, block := range disk.ContextMemory.Blocks {
		addMessages(block.Originals)
	}
	for _, run := range disk.Runs {
		add(run.OutputFile)
	}
	return slices.Sorted(maps.Keys(paths))
}

func (e *Engine) removeUnreferencedToolOutput(path string, activeSessions map[string]string) {
	for _, registered := range e.storage.Roots() {
		relative, err := filepath.Rel(registered.Directory, path)
		if err != nil {
			continue
		}
		parts := strings.Split(filepath.ToSlash(relative), "/")
		if len(parts) != 4 || parts[0] != "sessions" || !validSessionDirectoryID(parts[1]) || parts[2] != "tool-results" {
			continue
		}
		if activeSessions[parts[1]] != "" || !validToolOutputName(parts[3]) {
			return
		}
		directory, err := e.storage.Resolve(registered.ID)
		if err != nil {
			return
		}
		root, err := os.OpenRoot(directory)
		if err != nil {
			return
		}
		defer root.Close()
		folder, err := openSessionDirectory(root, parts[1])
		if err != nil {
			return
		}
		results, err := openRealDirectory(folder, "tool-results")
		if err == nil {
			name := parts[3]
			if ownedToolOutput(results, name) {
				_ = results.Remove(name)
			}
			_ = results.Close()
			_ = folder.Remove("tool-results")
		}
		_ = folder.Close()
		_ = root.Remove(filepath.Join("sessions", parts[1]))
		return
	}
}

func ownedToolOutput(results *os.Root, name string) bool {
	info, err := results.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if validStreamOutputName(name) {
		return true
	}
	file, err := results.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	digest := sha256.New()
	_, err = io.Copy(digest, file)
	return err == nil && hex.EncodeToString(digest.Sum(nil))+".txt" == name
}

func validToolOutputName(name string) bool {
	hash, ok := strings.CutSuffix(name, ".txt")
	return validStreamOutputName(name) || (ok && validRecordHash(hash))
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
