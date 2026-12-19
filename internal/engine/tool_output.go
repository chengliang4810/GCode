package engine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Tool output belongs to the conversation's original root. It is not a global
// cache or temporary file and must survive restart and runtime-root switches.
func (e *Engine) storeToolOutput(ctx context.Context, session contracts.Session, text string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path, err := e.writeToolOutput(session, text)
	if errors.Is(err, os.ErrNotExist) && ctx.Err() == nil {
		return e.writeToolOutput(session, text)
	}
	return path, err
}

func (e *Engine) writeToolOutput(session contracts.Session, text string) (string, error) {
	results, directory, err := e.toolOutputDirectory(session)
	if err != nil {
		return "", err
	}
	defer results.Close()
	data := []byte(text)
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:]) + ".txt"
	if err := storage.WriteBytesRoot(results, name, data); err != nil {
		return "", err
	}
	return filepath.Join(directory, name), nil
}

func (e *Engine) toolOutputDirectory(session contracts.Session) (*os.Root, string, error) {
	folder, err := e.openStoredSessionDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return nil, "", err
	}
	defer folder.Close()
	if err := folder.Mkdir("tool-results", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, "", err
	}
	results, err := openRealDirectory(folder, "tool-results")
	if err != nil {
		return nil, "", err
	}
	return results, results.Name(), nil
}

func (e *Engine) openToolOutput(session contracts.Session) (io.WriteCloser, string, error) {
	file, path, err := e.createToolOutput(session)
	if errors.Is(err, os.ErrNotExist) {
		return e.createToolOutput(session)
	}
	return file, path, err
}

func (e *Engine) createToolOutput(session contracts.Session) (io.WriteCloser, string, error) {
	directory, path, err := e.toolOutputDirectory(session)
	if err != nil {
		return nil, "", err
	}
	for {
		name := "stream-" + strings.ToLower(rand.Text()) + ".txt"
		file, err := directory.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			_ = directory.Close()
			return nil, "", err
		}
		return &durableToolOutput{File: file, directory: directory}, filepath.Join(path, name), nil
	}
}

type durableToolOutput struct {
	*os.File
	directory *os.Root
}

func (output *durableToolOutput) Close() error {
	err := errors.Join(output.File.Sync(), output.File.Close())
	if runtime.GOOS != "windows" {
		parent, openErr := output.directory.Open(".")
		if openErr == nil {
			openErr = errors.Join(parent.Sync(), parent.Close())
		}
		err = errors.Join(err, openErr)
	}
	return errors.Join(err, output.directory.Close())
}

func (e *Engine) ownedSessionToolOutputs(session contracts.Session) []string {
	folder, err := e.openStoredSessionDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return nil
	}
	defer folder.Close()
	results, err := openRealDirectory(folder, "tool-results")
	if err != nil {
		return nil
	}
	directory := results.Name()
	files, err := fs.ReadDir(results.FS(), ".")
	_ = results.Close()
	if err != nil {
		return nil
	}
	var paths []string
	for _, file := range files {
		name := file.Name()
		if file.Type().IsRegular() && validToolOutputName(name) {
			paths = append(paths, filepath.Join(directory, name))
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
