// Package memory keeps a host's durable, scoped preferences outside conversation history.
package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

type Service struct {
	mu    sync.RWMutex
	path  string
	state contracts.MemoryState
	epoch uint64
}

// Open uses the host's exclusively owned configuration directory.
func Open(root string) (*Service, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("memory directory is required")
	}
	s := &Service{path: filepath.Join(root, "memory.json")}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.state = contracts.MemoryState{Enabled: true, AutoCapture: true, Entries: []contracts.MemoryEntry{}}
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read memory: %w", err)
	}
	if err := json.Unmarshal(data, &s.state); err != nil {
		return nil, fmt.Errorf("decode memory: %w", err)
	}
	s.state.Restricted = false // Only the remote projection owns this flag.
	if err := validateState(s.state); err != nil {
		return nil, fmt.Errorf("load memory: %w", err)
	}
	return s, nil
}

// Snapshot is for settings management, never for building model context.
func (s *Service) Snapshot() contracts.MemoryState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.Clone()
}

func (s *Service) Enabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.Enabled
}

func (s *Service) Edit(cmd contracts.EditMemory) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, changed, err := s.editLocked(cmd, contracts.MemoryManual, "")
	if (changed || err == nil) && (cmd.Action != contracts.SaveMemory || cmd.ID != "") {
		// An in-flight tool must not undo a settings edit or repopulate a cleared store.
		s.epoch++
	}
	return err
}

// Capture is called once for a newly admitted human input, never on history replay.
func (s *Service) Capture(session contracts.Session, input model.Message) (bool, error) {
	text := userStatement(userText(session, input))
	if text == "" {
		return false, nil
	}
	cmd, source := extract(session.ProjectID, text)
	if source == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.state.Enabled || (!s.state.AutoCapture && source == contracts.MemoryPreference) {
		return false, nil
	}
	_, changed, err := s.editLocked(cmd, source, session.ID)
	return changed, err
}

// Recall returns just the bounded, quoted data section for a human query.
func (s *Service) Recall(session contracts.Session, query string) string {
	if !Eligible(session) {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return recall(s.state, session.ProjectID, query)
}

type Prompt struct {
	Rules  string
	Recall string
}

// Prompt reads the tool rules and per-request records from one snapshot.
func (s *Service) Prompt(session contracts.Session, input model.Message) Prompt {
	text := userText(session, input)
	if text == "" {
		return Prompt{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.state.Enabled {
		return Prompt{}
	}
	return Prompt{Rules: instructions(s.state.AutoCapture), Recall: recall(s.state, session.ProjectID, text)}
}

// Tool binds writes to the original user text. A nil result must be omitted.
func (s *Service) Tool(session contracts.Session, input model.Message, changed func()) agent.Tool {
	text := userText(session, input)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if text == "" || !s.state.Enabled {
		return nil
	}
	return &tool{service: s, projectID: session.ProjectID, sessionID: session.ID, text: text, changed: changed, epoch: s.epoch}
}

func Eligible(session contracts.Session) bool {
	if session.ID == "" || session.ParentRunID != "" || session.ManagedExecution() {
		return false
	}
	return session.TopLevel() || session.SideChat && session.ParentSessionID != ""
}

func userText(session contracts.Session, input model.Message) string {
	if !Eligible(session) || !input.UserInput || input.Role != "user" || input.Summary || input.CallID != "" || len(input.Calls) != 0 {
		return ""
	}
	return strings.TrimSpace(input.SourceText)
}
