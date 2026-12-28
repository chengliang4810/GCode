package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"

	"gcode/internal/applog"
	"gcode/internal/contracts"
	"gcode/internal/storage"
)

// MessageDrafts holds desktop-local composer text across device view changes.
// The empty session ID identifies the new-conversation canvas.
type MessageDrafts struct {
	path    string
	mu      sync.Mutex
	text    map[string]string
	queued  []queuedDraft
	sending string
	sendMu  sync.Mutex
	pending bool
	writing bool
	disk    sync.Mutex
}

type queuedDraft struct {
	session, request, text string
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
	s.scheduleWriteLocked()
}

func (s *MessageDrafts) prune(exists map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.text) + len(s.queued)
	pruneSessionMap(s.text, exists)
	s.queued = slices.DeleteFunc(s.queued, func(d queuedDraft) bool { return !exists[d.session] })
	if len(s.text)+len(s.queued) != before {
		s.scheduleWriteLocked()
	}
}

// The active document is independent of queued originals. The profile keeps
// both, including whitespace the host never receives.
func (s *MessageDrafts) enqueue(cmd contracts.SendMessage, text string, clear bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if clear {
		delete(s.text, cmd.SessionID)
	}
	if text != "" {
		s.queued = append(s.queued, queuedDraft{cmd.SessionID, cmd.RequestID, text})
	}
	s.scheduleWriteLocked()
}

func (s *MessageDrafts) forget(request string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.queued, func(d queuedDraft) bool { return d.request == request }); i >= 0 {
		s.queued = slices.Delete(s.queued, i, i+1)
		s.scheduleWriteLocked()
	}
}

// A profile has one text slot per conversation. Keep distinct submissions in
// order, then any text typed after them. Recovery never replays a command.
func (s *MessageDrafts) snapshotLocked() map[string]string {
	text := maps.Clone(s.text)
	for _, d := range slices.Backward(s.queued) {
		if d.request == s.sending {
			continue
		}
		value := d.text
		if newer := text[d.session]; newer != "" {
			value += "\n\n" + newer
		}
		text[d.session] = value
	}
	return text
}

// Cancellation closes admission before this runs. Join any local send whose
// result may not have reached the window, then hand unsent text to the next view.
func (s *MessageDrafts) finishView() error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	s.mu.Lock()
	if len(s.queued) > 0 {
		s.text = s.snapshotLocked()
		s.queued = nil
		s.pending = true
	}
	s.mu.Unlock()
	return s.flush()
}

func (s *MessageDrafts) scheduleWriteLocked() {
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
	text := s.snapshotLocked()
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
			return session.DeviceID == "local" && !session.ManagedExecution()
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
	send, ok := cmd.(contracts.SendMessage)
	s := a.messageDrafts
	if !ok || s == nil || send.ReplaceMessageID != "" {
		return cmd.Apply(a.ctx, a.service)
	}
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if err := a.ctx.Err(); err != nil {
		return err
	}
	// Make the clear durable before acceptance. Keep the original recoverable
	// on rejection even when shutdown prevents the UI callback from running.
	s.mu.Lock()
	s.sending, s.pending = send.RequestID, true
	s.mu.Unlock()
	err := s.flush()
	if err != nil {
		err = fmt.Errorf("save desktop draft before sending: %w", err)
	} else {
		err = cmd.Apply(a.ctx, a.service)
	}
	s.mu.Lock()
	s.sending = ""
	if err == nil {
		s.queued = slices.DeleteFunc(s.queued, func(d queuedDraft) bool { return d.request == send.RequestID })
	} else {
		s.scheduleWriteLocked()
	}
	s.mu.Unlock()
	return err
}
