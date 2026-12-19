package engine

import (
	"testing"

	"gcode/internal/contracts"
)

func TestEventResumeAfterRingWrapKeepsSequenceOrder(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	for range 200 {
		core.publishLocked(contracts.Event{Kind: "later"})
	}
	cursor := core.events.Sequence() - 3
	core.mu.Unlock()
	stream, err := core.SubscribeFrom(t.Context(), cursor)
	if err != nil {
		t.Fatal(err)
	}
	for expected := cursor + 1; expected <= cursor+3; expected++ {
		event := <-stream
		if event.Sequence != expected {
			t.Fatalf("wrapped ring replay out of order: want=%d got=%d", expected, event.Sequence)
		}
	}
	if event := <-stream; event.Snapshot == nil {
		t.Fatal("ring replay did not finish with owned snapshot")
	}
}

func TestEventResumeReplaysGapThenOwnedSnapshot(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	session := newTestSession(t, core, "", "resume")
	core.mu.Lock()
	core.publishLocked(contracts.Event{Kind: "run.started", SessionID: session.ID})
	cursor := core.events.Sequence()
	core.publishLocked(contracts.Event{Kind: "message.delta", SessionID: session.ID, Text: "missed text"})
	core.publishLocked(contracts.Event{Kind: "run.finished", SessionID: session.ID})
	core.mu.Unlock()
	stream, err := core.SubscribeFrom(t.Context(), cursor, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	first, second, snapshot := <-stream, <-stream, <-stream
	if first.Text != "missed text" || first.Sequence != cursor+1 || second.Kind != "run.finished" || snapshot.Snapshot == nil {
		t.Fatalf("resume order: %+v %+v %+v", first, second, snapshot)
	}
	snapshot.Snapshot.Sessions[0].Title = "consumer mutation"
	core.mu.Lock()
	defer core.mu.Unlock()
	if core.state.Sessions[core.state.SessionIndex(session.ID)].Title == "consumer mutation" {
		t.Fatal("resumed snapshot shares mutable state")
	}
}

func TestEventResumeExpiredCursorRebuildsAndJournalIsBounded(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	core.publishLocked(contracts.Event{Kind: "first"})
	cursor := core.events.Sequence()
	for range 130 {
		core.publishLocked(contracts.Event{Kind: "later"})
	}
	core.mu.Unlock()
	stream, err := core.SubscribeFrom(t.Context(), cursor)
	if err != nil {
		t.Fatal(err)
	}
	if first := <-stream; first.Kind != "snapshot" || first.Snapshot == nil {
		t.Fatalf("expired cursor did not rebuild: %+v", first)
	}
}

func TestEventResumeAcceptsZeroCursor(t *testing.T) {
	core := &Engine{
		state:      contracts.Snapshot{},
		background: t.Context(),
	}
	core.mu.Lock()
	core.publishLocked(contracts.Event{Kind: "first"})
	core.mu.Unlock()
	stream, err := core.SubscribeFrom(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if first := <-stream; first.Kind != "first" || first.Sequence != 1 {
		t.Fatalf("zero cursor skipped its first event: %+v", first)
	}
}
