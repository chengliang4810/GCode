package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/resources"
	sessionstore "gcode/internal/session/store"
	"gcode/internal/workspace"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

type Transcript struct {
	mu           sync.Mutex
	history      []entry
	redactionKey [32]byte
	file         os.FileInfo
	root         string
}

// Only fields actually exported to hooks are retained. Images, continuation
// bodies and accounting metadata do not invalidate the transcript.
type entry struct {
	role, text, callID string
	isError            bool
	calls              []model.Call
}

func (t *Transcript) Write(root, sessionID string, redact func(string) string, key [32]byte, read func(func([]model.Message)) error) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	path, err := t.write(root, sessionID, redact, key, read)
	if errors.Is(err, os.ErrNotExist) {
		return t.write(root, sessionID, redact, key, read)
	}
	return path, err
}

func (cached *Transcript) write(root, sessionID string, redact func(string) string, redactionKey [32]byte, read func(func([]model.Message)) error) (string, error) {
	handle, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer handle.Close()
	folder, err := sessionstore.OpenSessionDirectory(handle, sessionID)
	if err != nil {
		return "", err
	}
	defer folder.Close()
	path := filepath.Join(root, "sessions", sessionID, "hook-transcript.jsonl")
	info, statErr := folder.Lstat("hook-transcript.jsonl")
	appendable := statErr == nil && info.Mode().IsRegular() && cached.root == root &&
		cached.redactionKey == redactionKey && sessionstore.SameCachedFile(cached.file, info)
	var history []entry
	from := 0
	err = read(func(source []model.Message) {
		if appendable && cached.matches(source) {
			from = len(cached.history)
		} else {
			appendable = false
		}
		for _, m := range source[from:] {
			history = append(history, entry{role: m.Role, text: m.Text, callID: m.CallID, isError: m.IsError, calls: slices.Clone(m.Calls)})
		}
	})
	if err != nil {
		return "", err
	}
	if appendable && len(history) == 0 {
		return path, nil
	}
	var data bytes.Buffer
	encoder := json.NewEncoder(&data)
	for offset, message := range history {
		index := from + offset
		role := message.role
		if role == "tool" {
			role = "user"
		}
		content := make([]map[string]any, 0)
		if message.role == "tool" {
			content = append(content, map[string]any{"type": "tool_result", "tool_use_id": message.callID, "content": redact(message.text), "is_error": message.isError})
		} else {
			if message.text != "" {
				content = append(content, map[string]any{"type": "text", "text": redact(message.text)})
			}
			for _, call := range message.calls {
				var input any
				if err := json.Unmarshal([]byte(call.Arguments), &input); err != nil {
					input = map[string]any{"unparsed_arguments": call.Arguments}
				}
				content = append(content, map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name, "input": redactHookTranscriptValue(input, redact)})
			}
		}
		record := map[string]any{"type": role, "uuid": sessionID + "-" + strconv.Itoa(index), "sessionId": sessionID,
			"message": map[string]any{"role": role, "content": content}}
		if index > 0 {
			record["parentUuid"] = sessionID + "-" + strconv.Itoa(index-1)
		} else {
			record["parentUuid"] = nil
		}
		if err := encoder.Encode(record); err != nil {
			return "", fmt.Errorf("encode hook transcript: %w", err)
		}
	}
	if appendable {
		file, err := folder.OpenFile("hook-transcript.jsonl", os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return "", err
		}
		opened, err := file.Stat()
		if err != nil || !sessionstore.SameCachedFile(info, opened) {
			_ = file.Close()
			cached.file = nil
			return "", errors.New("hook transcript changed during append")
		}
		_, writeErr := file.Write(data.Bytes())
		info, statErr = file.Stat()
		err = errors.Join(writeErr, statErr, file.Close())
		if err != nil {
			cached.file = nil
			return "", err
		}
		cached.remember(from, history, root, redactionKey, info)
		return path, nil
	}
	var file *os.File
	var temporary string
	for {
		temporary = ".transcript-" + storage.NewShortID()
		file, err = folder.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		break
	}
	defer folder.Remove(temporary)
	if _, err := file.Write(data.Bytes()); err != nil {
		_ = file.Close()
		return "", err
	}
	info, statErr = file.Stat()
	if err := errors.Join(statErr, file.Close()); err != nil {
		return "", err
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		err = folder.Rename(temporary, "hook-transcript.jsonl")
		if err == nil {
			cached.remember(0, history, root, redactionKey, info)
			return path, nil
		}
		if errors.Is(err, os.ErrNotExist) || time.Now().After(deadline) {
			return "", fmt.Errorf("replace hook transcript: %w", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (c *Transcript) matches(source []model.Message) bool {
	if len(source) < len(c.history) {
		return false
	}
	for i, p := range c.history {
		m := source[i]
		if p.role != m.Role || p.text != m.Text || p.callID != m.CallID || p.isError != m.IsError || !slices.Equal(p.calls, m.Calls) {
			return false
		}
	}
	return true
}

func (c *Transcript) remember(from int, history []entry, root string, key [32]byte, info os.FileInfo) {
	if from == 0 {
		c.history = history
	} else {
		c.history = append(c.history[:from], history...)
	}
	c.root, c.redactionKey, c.file = root, key, info
}

func redactHookTranscriptValue(value any, redact func(string) string) any {
	switch typed := value.(type) {
	case string:
		return redact(typed)
	case map[string]any:
		clean := make(map[string]any, len(typed))
		for key, item := range typed {
			clean[redact(key)] = redactHookTranscriptValue(item, redact)
		}
		return clean
	case []any:
		for index, item := range typed {
			typed[index] = redactHookTranscriptValue(item, redact)
		}
	}
	return value
}

func removeEnvironment(store *storage.Store, session contracts.Session) error {
	directory, err := store.Resolve(session.StorageRootID)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	hooks, err := storage.OpenRealDirectory(root, "hooks")
	if err != nil {
		return err
	}
	defer hooks.Close()
	files, err := storage.OpenRealDirectory(hooks, "sessions")
	if err != nil {
		return err
	}
	defer files.Close()
	name := resources.HookEnvironmentName(session.ID)
	info, err := files.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return err
	}
	return storage.RemoveRoot(files, name)
}

// Explicit conversation deletion verifies ownership before collecting the
// derived transcript; malformed or foreign records are left untouched.
func Remove(store *storage.Store, journal *sessionstore.Repository, session contracts.Session) error {
	if err := removeEnvironment(store, session); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	const name = "hook-transcript.jsonl"
	folder, err := journal.OpenDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return err
	}
	defer folder.Close()
	info, err := folder.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	file, err := workspace.OpenReadOnly(folder, name)
	if err != nil {
		return err
	}
	owned, err := ownsHookTranscript(file, info, session.ID)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if !owned {
		return nil
	}
	current, err := folder.Lstat(name)
	if err != nil {
		return err
	}
	if !sessionstore.SameCachedFile(info, current) {
		return errors.New("hook transcript changed before removal")
	}
	return storage.RemoveRoot(folder, name)
}

func ownsHookTranscript(file *os.File, info os.FileInfo, sessionID string) (bool, error) {
	opened, err := file.Stat()
	if err != nil {
		return false, err
	}
	if !sessionstore.SameCachedFile(info, opened) {
		return false, errors.New("hook transcript changed while opening it")
	}
	decoder := json.NewDecoder(file)
	for index := 0; ; index++ {
		var record struct {
			SessionID string `json:"sessionId"`
			UUID      string `json:"uuid"`
		}
		err := decoder.Decode(&record)
		if err == io.EOF {
			return true, nil
		}
		if _, ok := errors.AsType[*os.PathError](err); ok {
			return false, err
		}
		if err != nil || record.SessionID != sessionID || record.UUID != sessionID+"-"+strconv.Itoa(index) {
			return false, nil
		}
	}
}
