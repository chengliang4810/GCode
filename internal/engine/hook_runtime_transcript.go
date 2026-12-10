package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Engine) writeHookTranscript(sessionID string) (string, error) {
	path, err := e.writeHookTranscriptOnce(sessionID)
	if errors.Is(err, os.ErrNotExist) {
		return e.writeHookTranscriptOnce(sessionID)
	}
	return path, err
}

func (e *Engine) writeHookTranscriptOnce(sessionID string) (string, error) {
	e.performance.hookMu.Lock()
	if e.performance.hookTranscripts == nil {
		e.performance.hookTranscripts = make(map[string]*hookTranscriptCache)
	}
	cached := e.performance.hookTranscripts[sessionID]
	if cached == nil {
		cached = &hookTranscriptCache{}
		e.performance.hookTranscripts[sessionID] = cached
	}
	e.performance.hookMu.Unlock()
	cached.mu.Lock()
	defer cached.mu.Unlock()
	redact, redactionKey := e.hookTextRedactorState(contracts.HookRule{})
	e.mu.Lock()
	index := e.sessionIndex(sessionID)
	if index < 0 {
		e.mu.Unlock()
		return "", errors.New("hook transcript session was not found")
	}
	rootID := e.state.Sessions[index].StorageRootID
	e.mu.Unlock()
	root, err := e.storage.Resolve(rootID)
	if err != nil {
		return "", fmt.Errorf("resolve hook transcript storage root: %w", err)
	}
	handle, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer handle.Close()
	folder, err := openSessionDirectory(handle, sessionID)
	if err != nil {
		return "", err
	}
	defer folder.Close()
	path := filepath.Join(root, "sessions", sessionID, "hook-transcript.jsonl")
	info, statErr := folder.Lstat("hook-transcript.jsonl")
	appendable := statErr == nil && info.Mode().IsRegular() && cached.root == root &&
		cached.redactionKey == redactionKey && sameCachedFile(cached.file, info)
	e.mu.Lock()
	source := e.history[sessionID]
	from := 0
	if len(source) < len(cached.history) {
		appendable = false
	}
	if appendable && len(source) >= len(cached.history) {
		from = len(cached.history)
		for i, previous := range cached.history {
			message := source[i]
			if previous.role != message.Role || previous.text != message.Text || previous.callID != message.CallID || previous.isError != message.IsError || !slices.Equal(previous.calls, message.Calls) {
				from = 0
				appendable = false
				break
			}
		}
	}
	if !appendable {
		from = 0
	}
	history := model.CloneMessages(source[from:])
	e.mu.Unlock()
	if appendable && len(history) == 0 {
		return path, nil
	}
	var data bytes.Buffer
	encoder := json.NewEncoder(&data)
	for offset, message := range history {
		index := from + offset
		role := message.Role
		if role == "tool" {
			role = "user"
		}
		content := make([]map[string]any, 0)
		if message.Role == "tool" {
			content = append(content, map[string]any{"type": "tool_result", "tool_use_id": message.CallID, "content": redact(message.Text), "is_error": message.IsError})
		} else {
			if message.Text != "" {
				content = append(content, map[string]any{"type": "text", "text": redact(message.Text)})
			}
			for _, call := range message.Calls {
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
		if err != nil || !sameCachedFile(info, opened) {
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
		temporary = ".transcript-" + newShortID()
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

// Metadata validates the cache without re-reading an unchanged immutable output.
func sameCachedFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func (c *hookTranscriptCache) remember(from int, history []model.Message, root string, key [32]byte, info os.FileInfo) {
	if from == 0 {
		clear(c.history)
		c.history = nil
	} else {
		c.history = c.history[:from]
	}
	for _, m := range history {
		c.history = append(c.history, hookTranscriptMessage{role: m.Role, text: m.Text, callID: m.CallID, isError: m.IsError, calls: slices.Clone(m.Calls)})
	}
	c.root, c.redactionKey, c.file = root, key, info
}

func redactHookTranscriptValue(value any, redact func(string) string) any {
	switch typed := value.(type) {
	case string:
		return redact(typed)
	case map[string]any:
		for key, item := range typed {
			typed[key] = redactHookTranscriptValue(item, redact)
		}
	case []any:
		for index, item := range typed {
			typed[index] = redactHookTranscriptValue(item, redact)
		}
	}
	return value
}

// Explicit conversation deletion verifies ownership before collecting the
// derived transcript; malformed or foreign records are left untouched.
func (e *Engine) removeHookTranscript(session contracts.Session) {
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
	info, err := folder.Lstat("hook-transcript.jsonl")
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	file, err := folder.Open("hook-transcript.jsonl")
	if err != nil {
		return
	}
	opened, err := file.Stat()
	if err != nil || !sameCachedFile(info, opened) {
		_ = file.Close()
		return
	}
	decoder := json.NewDecoder(file)
	owned := true
	for index := 0; ; index++ {
		var record struct {
			SessionID string `json:"sessionId"`
			UUID      string `json:"uuid"`
		}
		err := decoder.Decode(&record)
		if err == io.EOF {
			break
		}
		if err != nil || record.SessionID != session.ID || record.UUID != session.ID+"-"+strconv.Itoa(index) {
			owned = false
			break
		}
	}
	_ = file.Close()
	current, err := folder.Lstat("hook-transcript.jsonl")
	if owned && err == nil && sameCachedFile(info, current) {
		_ = folder.Remove("hook-transcript.jsonl")
	}
}
