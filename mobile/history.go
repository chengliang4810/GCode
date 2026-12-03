package main

import (
	"slices"

	"gcode/internal/contracts"
)

const (
	transcriptLimit = 200
	historyPageSize = 100
)

// A scoped event subscription supplies the complete transcript, unlike the
// shell's tail. The remote Messages endpoint pages forward from the oldest
// message and has no before cursor. Page the held projection directly so an
// earlier page costs no request and cannot replace a newer stream update.
// This state only remembers which message starts each expanded view.
type transcriptHistory struct {
	first       map[string]string
	watchFailed bool
}

type historyView struct {
	start       int
	loading     bool
	unavailable bool
	canRetry    bool
	canPage     bool
	linked      bool
}

func (l *link) historyViewLocked(sessionID string, messages []contracts.Message) historyView {
	view := historyView{start: recentHistoryStart(messages), linked: l.client != nil}
	confirmed := l.historyReceived == sessionID
	if !confirmed {
		view.unavailable = l.phase == phaseLost || view.linked && l.history.watchFailed
		view.loading = !view.unavailable && (view.linked || l.phase == phaseConnecting)
		view.canRetry = view.unavailable && view.linked && l.conn != nil
		if view.loading || view.unavailable {
			return view
		}
	}
	if first := l.history.first[sessionID]; first != "" {
		if index := slices.IndexFunc(messages, func(message contracts.Message) bool { return message.ID == first }); index >= 0 {
			view.start = min(index, view.start)
		}
	}
	view.canPage = view.start > 0
	return view
}

func (l *link) revealEarlier(sessionID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	messages := l.mirror.state.Messages[sessionID]
	view := l.historyViewLocked(sessionID, messages)
	if !view.canPage {
		return
	}
	if l.history.first == nil {
		l.history.first = make(map[string]string)
	}
	start := historyEntryStart(messages, max(0, view.start-historyPageSize))
	l.history.first[sessionID] = messages[start].ID
}

// findHistory reads the same immutable projection as the transcript, before
// the viewport window is applied. The mirror replaces messages on updates.
func (l *link) findHistory(sessionID string) ([]contracts.Message, historyView) {
	l.mu.Lock()
	defer l.mu.Unlock()
	messages := l.mirror.state.Messages[sessionID]
	history := l.historyViewLocked(sessionID, messages)
	if history.loading || history.unavailable {
		return nil, history
	}
	return messages, history
}

func (l *link) revealHistoryEntry(sessionID, entryID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	messages := l.mirror.state.Messages[sessionID]
	history := l.historyViewLocked(sessionID, messages)
	if history.loading || history.unavailable {
		return false
	}
	index := slices.IndexFunc(messages, func(message contracts.Message) bool { return message.ID == entryID })
	if index < 0 {
		return false
	}
	if index < history.start {
		if l.history.first == nil {
			l.history.first = make(map[string]string)
		}
		l.history.first[sessionID] = messages[historyEntryStart(messages, index)].ID
	}
	return true
}

func recentHistoryStart(messages []contracts.Message) int {
	return historyEntryStart(messages, max(0, len(messages)-transcriptLimit))
}

// Match transcript.Entries at a page boundary so expanding the history never
// changes the identity or grouping of the first entry already on screen.
func historyEntryStart(messages []contracts.Message, start int) int {
	if start == 0 || messages[start].Role != "assistant" {
		return start
	}
	entry := start
	for entry > 0 && messages[entry-1].Role == "assistant" {
		entry--
	}
	for i := entry + 1; i <= start; i++ {
		current := messages[i]
		sameTurn := current.TurnID != "" && current.TurnID == messages[entry].TurnID
		continues := current.ContinuationOf != "" && current.ContinuationOf == messages[i-1].ID
		if !sameTurn && !continues {
			entry = i
		}
	}
	return entry
}

func (l *link) noteHistoryWatchError(version uint64) {
	l.mu.Lock()
	current := l.watchAttempt == version
	if current {
		l.history.watchFailed = true
	}
	l.mu.Unlock()
	if current {
		l.notify()
	}
}
