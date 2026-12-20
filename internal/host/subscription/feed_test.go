package subscription

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestReplayIsBoundedAndRespectsScope(t *testing.T) {
	var f Feed
	state := contracts.Snapshot{}
	for range historyLimit + 2 {
		state.Revision++
		f.Publish(contracts.Event{Kind: contracts.EventMessageDelta, Revision: state.Revision, SessionID: "one", Text: "one only"}, nil, nil, nil)
	}
	after := uint64(2)
	hidden := f.Subscribe(state, []string{"two"}, &after)
	defer f.Remove(hidden)
	for i := range historyLimit {
		event := <-hidden
		if event.Sequence != after+uint64(i)+1 || event.Text != "" {
			t.Fatalf("unexpected replay %v", event)
		}
	}
	if ev := <-hidden; ev.Snapshot == nil {
		t.Fatal("missing snapshot")
	}
	stale := uint64(1)
	expired := f.Subscribe(state, []string{"one"}, &stale)
	f.Remove(expired)
	if ev := <-expired; ev.Snapshot == nil {
		t.Fatal("replayed expired history")
	}
	f.Remove(hidden)
	f.Publish(contracts.Event{Kind: contracts.EventMessageDelta, Revision: state.Revision, SessionID: "one", Text: strings.Repeat("x", eventLimit+1)}, nil, nil, nil)
	if len(f.records) != 0 || f.floor != f.Sequence() {
		t.Fatal("oversized payload retained")
	}
}
