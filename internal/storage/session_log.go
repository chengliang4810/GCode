package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/diagnostics"
)

const sessionLogDirectory = "logs/session"

// AppendSessionLog writes a diagnostic to the session's storage root. The
// engine serializes writes with session changes and stops them before cleanup.
func AppendSessionLog(store *Store, rootID, sessionID string, line []byte) error {
	name, err := sessionLogName(sessionID)
	if err != nil {
		return err
	}
	return appendDiagnosticLog(store, rootID, sessionLogDirectory, name, line)
}

// AppendDiagnosticLog writes to a category selected by the application.
func AppendDiagnosticLog(store *Store, category, name string, line []byte) error {
	if !validDiagnosticName(category) || !validDiagnosticName(name) || !filepath.IsLocal(name+".log") {
		return errors.New("invalid diagnostic log path")
	}
	return appendDiagnosticLog(store, store.ActiveRootID(), "logs/"+category, name+".log", line)
}

func validDiagnosticName(value string) bool {
	return len(value) > 0 && len(value) <= 120 && strings.IndexFunc(value, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_'
	}) == -1
}

func appendDiagnosticLog(store *Store, rootID, directory, name string, line []byte) (err error) {
	if len(line) > RuntimeLogMaxFileBytes {
		return errors.New("session log entry exceeds file size limit")
	}
	root, err := openRegisteredRuntimeRoot(store, rootID)
	if err != nil {
		return err
	}
	defer root.Close()
	v := store.logVolume(rootID)
	v.files.Lock()
	defer v.files.Unlock()
	if !canLog(store.checkLogSpace(v, root.Name(), len(line), false)) {
		return nil
	}
	defer func() {
		if errors.Is(store.logWriteError(v, err), diagnostics.ErrLogSpace) {
			err = nil
		}
	}()
	dir, err := openRuntimeDirectory(root, directory)
	if err != nil {
		return err
	}
	defer dir.Close()
	file, err := openRuntimeRegular(dir, name, os.O_CREATE|os.O_WRONLY|os.O_APPEND)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err == nil && info.Size()+int64(len(line)) > RuntimeLogMaxFileBytes {
		// Windows append-only handles cannot truncate. Use a write handle
		// only at rollover and check its identity before changing the file.
		writer, openErr := openRuntimeRegular(dir, name, os.O_WRONLY)
		if openErr != nil {
			return errors.Join(openErr, file.Close())
		}
		current, statErr := writer.Stat()
		switch {
		case statErr != nil:
			err = statErr
		case !os.SameFile(info, current):
			err = errors.New("diagnostic log changed during rotation")
		default:
			err = writer.Truncate(0)
		}
		err = errors.Join(err, writer.Close())
	}
	if err == nil {
		n, writeErr := file.Write(line)
		err = writeErr
		v.logBytes += int64(n)
		if info.Size() == 0 {
			v.newFiles++
		}
		if v.newFiles >= 32 || v.logBytes >= 4<<20 {
			store.requestLogMaintenance()
		}
	}
	return errors.Join(err, file.Close())
}

// RemoveSessionLogs removes session logs from all registered roots.
func RemoveSessionLogs(store *Store, sessionID string) error {
	var result error
	for _, root := range store.Roots() {
		if err := removeSessionLog(store, root.ID, sessionID); err != nil {
			result = errors.Join(result, fmt.Errorf("data root %s: %w", root.ID, err))
		}
	}
	return result
}

func removeSessionLog(store *Store, rootID, sessionID string) error {
	name, err := sessionLogName(sessionID)
	if err != nil {
		return err
	}
	root, err := openRegisteredRuntimeRoot(store, rootID)
	if err != nil {
		return err
	}
	defer root.Close()
	v := store.logVolume(rootID)
	v.files.Lock()
	defer v.files.Unlock()
	logs, err := OpenRealDirectory(root, "logs")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer logs.Close()
	dir, err := OpenRealDirectory(logs, "session")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("session log is not a regular file")
	}
	return dir.Remove(name)
}

func sessionLogName(id string) (string, error) {
	value := strings.TrimPrefix(id, "session-")
	if ValidShortID(value) {
		return id + ".log", nil
	}
	return "", errors.New("invalid session log identity")
}
