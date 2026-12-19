package engine

import (
	"errors"
	"fmt"
	"gcode/internal/session/hooks"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Engine) writeHookTranscript(sessionID string, rules []contracts.HookRule) (string, error) {
	e.mu.Lock()
	index := e.state.SessionIndex(sessionID)
	if index < 0 {
		e.mu.Unlock()
		return "", errors.New("hook transcript session was not found")
	}
	rootID := e.state.Sessions[index].StorageRootID
	if e.hookFiles == nil {
		e.hookFiles = make(map[string]*hooks.Transcript)
	}
	cached := e.hookFiles[sessionID]
	if cached == nil {
		cached = &hooks.Transcript{}
		e.hookFiles[sessionID] = cached
	}
	ids := []string{sessionID}
	e.retainSessionDataLocked(ids)
	e.mu.Unlock()
	defer func() { e.mu.Lock(); e.releaseSessionDataLocked(ids); e.mu.Unlock() }()
	root, err := e.storage.Resolve(rootID)
	if err != nil {
		return "", fmt.Errorf("resolve hook transcript storage root: %w", err)
	}
	redact, key := e.hookTextRedactorState(sessionID, rules)
	return cached.Write(root, sessionID, redact, key, func(copyHistory func([]model.Message)) error {
		e.mu.Lock()
		defer e.mu.Unlock()
		if err := e.journal.EnsureLoaded(sessionID); err != nil {
			return err
		}
		copyHistory(e.journal.Transcripts[sessionID].History)
		return nil
	})
}

func (e *Engine) removeHookTranscript(session contracts.Session) error {
	return hooks.Remove(e.storage, &e.journal, session)
}
