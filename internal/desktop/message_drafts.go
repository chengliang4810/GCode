package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/applog"
	"maps"
	"os"
	"strings"
	"sync"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

// MessageDrafts holds desktop-local composer text across device view changes.
// The empty session ID identifies the new-conversation canvas.
type MessageDrafts struct {
	path    string
	mu      sync.Mutex
	text    map[string]string
	pending bool
	writing bool
	disk    sync.Mutex
}

// OpenMessageDrafts reads the desktop profile before attaching a local view.
func OpenMessageDrafts(path string) *MessageDrafts {
	s := &MessageDrafts{path: path, text: make(map[string]string)}
	data, err := os.ReadFile(path)
	if err == nil {
		var text map[string]string
		err = json.Unmarshal(data, &text)
		if err == nil && text != nil {
			s.text = text
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		applog.Printf(applog.Desktop, "", "load desktop drafts: %v", err)
	}
	return s
}

func (s *MessageDrafts) get(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text[id]
}

func (s *MessageDrafts) set(id, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.text[id] == text {
		return
	}
	if text == "" {
		delete(s.text, id)
	} else {
		s.text[id] = text
	}
	s.pending = true
	if !s.writing {
		s.writing = true
		go s.writePending()
	}
}

func (s *MessageDrafts) writePending() {
	for {
		err := s.flush()
		s.mu.Lock()
		if err != nil || !s.pending {
			s.writing = false
			s.mu.Unlock()
			if err != nil {
				applog.Printf(applog.Desktop, "", "save desktop drafts: %v", err)
			}
			return
		}
		s.mu.Unlock()
	}
}

// flush runs off the UI thread. A serialized writer prevents an old snapshot
// from overwriting a newer clear, even when a device view is being retired.
func (s *MessageDrafts) flush() error {
	s.disk.Lock()
	defer s.disk.Unlock()
	s.mu.Lock()
	if !s.pending {
		s.mu.Unlock()
		return nil
	}
	text := maps.Clone(s.text)
	s.pending = false
	s.mu.Unlock()
	if err := storage.WriteJSON(s.path, text); err != nil {
		s.mu.Lock()
		s.pending = true
		s.mu.Unlock()
		return err
	}
	return nil
}

func (a *App) localMessageDraft(id string) bool {
	if a.messageDrafts == nil {
		return false
	}
	if id == "" {
		return a.deviceID == "local" || a.deviceID == ""
	}
	for _, session := range a.state.Sessions {
		if session.ID == id {
			return session.DeviceID == "local" && session.TopLevel()
		}
	}
	return false
}

func (a *App) saveMessageDraft(id, text string) {
	if a.localMessageDraft(id) {
		a.messageDrafts.set(id, text)
	}
}

func (a *App) executeOperation(cmd contracts.Operation) error {
	if cmd, ok := cmd.(contracts.UpdateSettings); ok && cmd.Settings != nil {
		return a.executeSettingsCommand(cmd)
	}
	if cmd, ok := cmd.(contracts.SendMessage); ok && a.messageDrafts != nil && cmd.Send != nil && strings.HasPrefix(cmd.Send.RequestID, "primary:") {
		// The editor has already cleared the submitted text. Make that clear
		// durable before the core can accept the request.
		if err := a.messageDrafts.flush(); err != nil {
			return fmt.Errorf("save desktop draft before sending: %w", err)
		}
	}
	return cmd.Apply(a.ctx, a.service)
}

func (a *App) executeSettingsCommand(cmd contracts.UpdateSettings) error {
	a.settingsWriteMu.Lock()
	defer a.settingsWriteMu.Unlock()
	settings := *cmd.Settings
	base := settings.Revision
	if base == a.settingsWriteBase && a.settingsWriteRevision > base {
		// Queued edits can follow this window's prior save. The host still
		// rejects the write if another client advanced the revision meanwhile.
		settings.Revision = a.settingsWriteRevision
	}
	cmd.Settings = &settings
	if err := a.service.UpdateSettings(a.ctx, cmd); err != nil {
		return err
	}
	a.settingsWriteBase, a.settingsWriteRevision = base, settings.Revision+1
	return nil
}
