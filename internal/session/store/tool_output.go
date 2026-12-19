package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"gcode/internal/contracts"
	"gcode/internal/storage"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Tool output belongs to the conversation's original root. It is not a global
// cache or temporary file and must survive restart and runtime-root switches.
func (e *Repository) StoreOutput(ctx context.Context, session contracts.Session, text string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path, err := e.writeToolOutput(session, text)
	if errors.Is(err, os.ErrNotExist) && ctx.Err() == nil {
		return e.writeToolOutput(session, text)
	}
	return path, err
}

func (e *Repository) writeToolOutput(session contracts.Session, text string) (string, error) {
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

func (e *Repository) toolOutputDirectory(session contracts.Session) (*os.Root, string, error) {
	folder, err := e.OpenDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return nil, "", err
	}
	defer folder.Close()
	if err := folder.Mkdir("tool-results", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, "", err
	}
	results, err := storage.OpenRealDirectory(folder, "tool-results")
	if err != nil {
		return nil, "", err
	}
	return results, results.Name(), nil
}

func (e *Repository) OpenOutput(session contracts.Session) (io.WriteCloser, string, error) {
	file, path, err := e.createToolOutput(session)
	if errors.Is(err, os.ErrNotExist) {
		return e.createToolOutput(session)
	}
	return file, path, err
}

func (e *Repository) createToolOutput(session contracts.Session) (io.WriteCloser, string, error) {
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

func (e *Repository) OwnedOutputs(session contracts.Session) ([]string, error) {
	folder, err := e.OpenDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	results, err := storage.OpenRealDirectory(folder, "tool-results")
	if err != nil {
		return nil, err
	}
	directory := results.Name()
	files, err := fs.ReadDir(results.FS(), ".")
	_ = results.Close()
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, file := range files {
		name := file.Name()
		if file.Type().IsRegular() && validToolOutputName(name) {
			paths = append(paths, filepath.Join(directory, name))
		}
	}
	_ = folder.Remove("tool-results") // only removes an empty directory
	return paths, nil
}

func (e *Repository) RemoveOutput(path string, activeSessions map[string]string) error {
	for _, registered := range e.storage.Roots() {
		relative, err := filepath.Rel(registered.Directory, path)
		if err != nil {
			continue
		}
		parts := strings.Split(filepath.ToSlash(relative), "/")
		if len(parts) != 4 || parts[0] != "sessions" || !ValidSessionDirectoryID(parts[1]) || parts[2] != "tool-results" {
			continue
		}
		if activeSessions[parts[1]] != "" || !validToolOutputName(parts[3]) {
			return nil
		}
		folder, err := e.OpenDirectory(registered.ID, parts[1])
		if err != nil {
			return err
		}
		results, err := storage.OpenRealDirectory(folder, "tool-results")
		if err != nil {
			_ = folder.Close()
			return err
		}
		name := parts[3]
		owned, err := ownedToolOutput(results, name)
		if err == nil && owned {
			err = storage.RemoveRoot(results, name)
		}
		if err = errors.Join(err, results.Close()); err != nil {
			_ = folder.Close()
			return err
		}
		_ = folder.Remove("tool-results")
		if err := folder.Close(); err != nil {
			return err
		}
		e.ReleaseEmpty(contracts.Session{ID: parts[1], StorageRootID: registered.ID})
		return nil
	}
	return nil
}

func ownedToolOutput(results *os.Root, name string) (bool, error) {
	info, err := results.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return false, err
	}
	if validStreamOutputName(name) {
		return true, nil
	}
	file, err := results.Open(name)
	if err != nil {
		return false, err
	}
	digest := sha256.New()
	_, err = io.Copy(digest, file)
	return hex.EncodeToString(digest.Sum(nil))+".txt" == name, errors.Join(err, file.Close())
}

func validToolOutputName(name string) bool {
	hash, ok := strings.CutSuffix(name, ".txt")
	return validStreamOutputName(name) || (ok && ValidRecordHash(hash))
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
