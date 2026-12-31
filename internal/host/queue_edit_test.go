package host

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func TestQueueEditRejectsStaleTextWithoutWriting(t *testing.T) {
	core, id := queueCore(t)
	ctx := t.Context()
	events, err := core.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	<-events
	row := queuedRow(id, "q", "A", time.Now())
	core.mu.Lock()
	core.state.Queue = append(core.state.Queue, row)
	session := core.state.Sessions[core.state.SessionIndex(id)]
	core.mu.Unlock()
	edit := contracts.EditQueuedMessage{SessionID: id, ID: row.ID, ExpectedText: &row.Text, Text: "B\n"}
	if err := core.EditQueuedMessage(ctx, edit); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-events:
		if event.Kind != contracts.EventQueueChanged || event.SessionID != id {
			t.Fatalf("unexpected event: %s for %q", event.Kind, event.SessionID)
		}
	default:
		t.Fatal("missing queue edit event")
	}
	folder, err := core.journal.OpenDirectory(session.StorageRootID, id)
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	files := func() ([]byte, []byte) {
		t.Helper()
		index, err := os.ReadFile(filepath.Join(core.storage.ConfigDirectory(), storage.IndexFile))
		if err != nil {
			t.Fatal(err)
		}
		journal, err := folder.ReadFile(storage.SessionJournal)
		if err != nil {
			t.Fatal(err)
		}
		return index, journal
	}
	index, journal := files()
	stale := edit
	stale.Text = "C"
	if err := core.EditQueuedMessage(ctx, stale); !errors.Is(err, contracts.ErrQueueChanged) {
		t.Errorf("stale edit returned %v, want queue conflict", err)
	}
	stale.ExpectedText = new("B")
	if err := core.EditQueuedMessage(ctx, stale); !errors.Is(err, contracts.ErrQueueChanged) {
		t.Errorf("expected exact comparison including trailing newline, got %v", err)
	}
	select {
	case event := <-events:
		t.Errorf("rejected edit published %s", event.Kind)
	default:
	}
	if gotIndex, gotJournal := files(); !bytes.Equal(index, gotIndex) || !bytes.Equal(journal, gotJournal) {
		t.Errorf("rejected edit changed storage: index changed=%t, journal bytes %d -> %d", !bytes.Equal(index, gotIndex), len(journal), len(gotJournal))
	}
	state, err := core.Snapshot(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	disk, err := core.journal.Read(session, core.journal.Records[id])
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for source, rows := range map[string][]contracts.QueuedMessage{"snapshot": state.Queue, "journal": disk.Queue} {
		if len(rows) != 1 || rows[0].ID != row.ID || rows[0].Text != edit.Text || rows[0].Prompt != edit.Text {
			t.Errorf("%s should retain the first edit %q: %+v", source, edit.Text, rows)
		}
	}
}

func TestConcurrentQueueEditsCommitOnce(t *testing.T) {
	core, id := queueCore(t)
	ctx := t.Context()
	events, err := core.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	<-events
	row := queuedRow(id, "q", "original", time.Now())
	core.mu.Lock()
	core.state.Queue = append(core.state.Queue, row)
	core.mu.Unlock()

	start := make(chan struct{})
	var ready, done sync.WaitGroup
	texts := [2]string{"first", "second"}
	var results [2]error
	ready.Add(len(texts))
	for i, text := range texts {
		done.Go(func() {
			edit := contracts.EditQueuedMessage{SessionID: id, ID: row.ID, ExpectedText: &row.Text, Text: text}
			ready.Done()
			<-start
			results[i] = core.EditQueuedMessage(ctx, edit)
		})
	}
	ready.Wait()
	close(start)
	done.Wait()
	winner := 0
	if results[1] == nil {
		winner = 1
	}
	if results[winner] != nil || !errors.Is(results[1-winner], contracts.ErrQueueChanged) {
		t.Fatalf("expected one accepted edit and one conflict, got %v", results)
	}
	if len(events) != 1 || (<-events).Kind != contracts.EventQueueChanged {
		t.Fatal("expected exactly one queue event")
	}
	state, err := core.Snapshot(ctx, id)
	if err != nil || len(state.Queue) != 1 || state.Queue[0].Text != texts[winner] || state.Queue[0].Prompt != texts[winner] {
		t.Fatalf("queue=%+v, err=%v, winner=%q", state.Queue, err, texts[winner])
	}
}
