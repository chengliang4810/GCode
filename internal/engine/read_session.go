package engine

import (
	"context"
	"errors"
	sessions "gcode/internal/session"
)

func (e *Engine) readLinkedSession(ctx context.Context, sourceID, targetID, cursor string) (sessions.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for {
		if err := e.checkLocked(ctx); err != nil {
			return sessions.Page{}, err
		}
		target := e.state.SessionIndex(targetID)
		if sourceID == targetID || target < 0 || !e.state.Sessions[target].TopLevel() || !sessions.ReferencesSession(e.state.Messages[sourceID], targetID) {
			return sessions.Page{}, errors.New("read_session requires a session linked by the user in this chat")
		}
		if e.journal.Transcripts.Loaded(targetID) {
			return sessions.ReadPage(e.state.Messages[targetID], cursor)
		}
		session, record := e.state.Sessions[target], e.journal.Records[targetID]
		e.mu.Unlock()
		disk, err := e.journal.Read(session, record)
		var page sessions.Page
		if err == nil {
			page, err = sessions.ReadPage(disk.Messages, cursor)
		}
		e.mu.Lock()
		if ctx.Err() != nil {
			return sessions.Page{}, ctx.Err()
		}
		if e.journal.Records[targetID] != record || e.journal.Transcripts.Loaded(targetID) {
			continue
		}
		if e.closed || e.state.SessionIndex(targetID) < 0 || !sessions.ReferencesSession(e.state.Messages[sourceID], targetID) {
			return sessions.Page{}, errors.New("linked session is no longer available")
		}
		return page, err
	}
}
