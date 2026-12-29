package subscription

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/projection"
)

const (
	historyLimit = 128
	eventLimit   = 64 << 10
)

type journal struct {
	sequence, floor uint64
	records         []contracts.Event
	head            int
}

func (j *journal) add(event contracts.Event) {
	event.Message, event.Snapshot, event.Update = nil, nil, nil
	n := len(event.ActivityGlyph) + len(event.ResourceID) + len(event.Error) + len(event.MessageID) + len(event.BlockKind) + len(event.EventID) +
		len(event.Kind) + len(event.SessionID) + len(event.RunID) + len(event.RequestID) + len(event.Text)
	if n > eventLimit {
		j.records = nil
		j.head, j.floor = 0, j.sequence
		return
	}
	event = ownedEvent(event)
	if len(j.records) < historyLimit {
		j.records = append(j.records, event)
		return
	}
	j.floor = j.records[j.head].Sequence
	j.records[j.head] = event
	j.head = (j.head + 1) % historyLimit
}

func (j *journal) replay(after uint64, to *listener) {
	if after < j.floor || after > j.sequence {
		return
	}
	for i := range j.records {
		event := j.records[(j.head+i)%len(j.records)]
		if event.Sequence <= after {
			continue
		}
		if event.SessionID != "" && !slices.Contains(to.ids, event.SessionID) {
			event.Text = ""
		}
		to.events <- ownedEvent(event)
	}
}

func ownedEvent(event contracts.Event) contracts.Event {
	if event.ExitCode != nil {
		v := *event.ExitCode
		event.ExitCode = &v
	}
	return event
}

type listener struct {
	events chan contracts.Event
	ids    []string
}

// Feed follows the host's commit order. Registration, publication and removal
// run in that order under the same state lock.
type Feed struct {
	journal
	listeners map[<-chan contracts.Event]*listener
}

func (f *Feed) Sequence() uint64 { return f.sequence }

func (f *Feed) Subscribe(initial contracts.Snapshot, ids []string, after *uint64) <-chan contracts.Event {
	if f.listeners == nil {
		f.listeners = make(map[<-chan contracts.Event]*listener)
	}
	l := &listener{events: make(chan contracts.Event, 2*historyLimit), ids: slices.Clone(ids)}
	f.listeners[l.events] = l
	if after != nil {
		f.replay(*after, l)
	}
	l.events <- snapshotEvent(initial, l.ids, f.sequence)
	return l.events
}

func (f *Feed) Remove(ch <-chan contracts.Event) {
	l := f.listeners[ch]
	if l == nil {
		return
	}
	delete(f.listeners, ch)
	close(l.events)
}

func snapshotEvent(snapshot contracts.Snapshot, ids []string, sequence uint64) contracts.Event {
	return contracts.Event{Kind: contracts.EventSnapshot, Revision: snapshot.Revision, Sequence: sequence,
		Snapshot: &snapshot, MessagesUnchanged: len(ids) == 0}
}

type Snapshot func(...string) contracts.Snapshot
type Update func([]contracts.Domain, []string) *projection.Sections

func (f *Feed) Publish(event contracts.Event, domains []contracts.Domain, snapshot Snapshot, update Update) {
	f.sequence++
	event.Sequence = f.sequence
	f.add(event)
	if len(f.listeners) == 0 {
		return
	}
	metadata := event.Message == nil && event.Kind != contracts.EventMessageDelta
	for _, l := range f.listeners {
		owned := ownedEvent(event)
		switch {
		case metadata:
			owned.Update = update(domains, l.ids)
		case !slices.Contains(l.ids, event.SessionID):
			owned.Message = nil
			if event.Kind == contracts.EventMessageDelta {
				owned.Text = ""
			}
		case event.Message != nil:
			message := event.Message.Clone()
			owned.Message = &message
		}
		select {
		case l.events <- owned:
		default:
			for len(l.events) > 0 {
				select {
				case <-l.events:
				default:
				}
			}
			l.events <- snapshotEvent(snapshot(l.ids...), l.ids, f.sequence)
		}
	}
}
