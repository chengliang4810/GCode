package subscription

import (
	"slices"

	"gcode/internal/contracts"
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
	n := len(event.ResourceID) + len(event.Error) + len(event.MessageID) + len(event.BlockKind) + len(event.EventID) +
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

type generation struct{ files, automations uint64 }

type listener struct {
	events chan contracts.Event
	ids    []string
	seen   generation
}

// Feed follows the host's commit order. Registration, publication and removal
// run in that order under the same state lock.
type Feed struct {
	journal
	listeners   map[<-chan contracts.Event]*listener
	current     generation
	files       []contracts.File
	automations []contracts.AutomationRun
}

func (f *Feed) Sequence() uint64 { return f.sequence }

func (f *Feed) Subscribe(initial contracts.Snapshot, ids []string, after *uint64) <-chan contracts.Event {
	if f.listeners == nil {
		f.listeners = make(map[<-chan contracts.Event]*listener)
	}
	f.refresh(&initial)
	l := &listener{events: make(chan contracts.Event, 2*historyLimit), ids: slices.Clone(ids), seen: f.current}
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
	if len(f.listeners) == 0 {
		f.files = nil
		f.automations = nil
	}
}

func snapshotEvent(snapshot contracts.Snapshot, ids []string, sequence uint64) contracts.Event {
	return contracts.Event{Kind: contracts.EventSnapshot, Revision: snapshot.Revision, Sequence: sequence,
		Snapshot: &snapshot, MessagesUnchanged: len(ids) == 0}
}

func (f *Feed) refresh(state *contracts.Snapshot) {
	if !slices.Equal(f.files, state.Files) {
		f.files = slices.Clone(state.Files)
		f.current.files++
	}
	if !slices.Equal(f.automations, state.AutomationRuns) {
		f.automations = slices.Clone(state.AutomationRuns)
		f.current.automations++
	}
}

type Snapshot func(...string) contracts.Snapshot
type Update func([]contracts.Domain, []string) *contracts.Sections

func (f *Feed) Publish(event contracts.Event, state *contracts.Snapshot, domains []contracts.Domain, snapshot Snapshot, update Update) {
	f.sequence++
	event.Sequence = f.sequence
	event.Revision = state.Revision
	f.add(event)
	if len(f.listeners) == 0 {
		return
	}
	metadata := event.Message == nil && event.Kind != contracts.EventMessageDelta
	full := metadata && domains == nil
	files := full || slices.Contains(domains, contracts.DomainFiles)
	automations := full || slices.Contains(domains, contracts.DomainAutomationRuns)
	if files || automations {
		f.refresh(state)
	}
	for _, l := range f.listeners {
		owned := ownedEvent(event)
		switch {
		case full:
			value := snapshot(l.ids...)
			owned.FilesUnchanged = l.seen.files == f.current.files
			owned.AutomationRunsUnchanged = l.seen.automations == f.current.automations
			owned.MessagesUnchanged = len(l.ids) == 0
			if owned.FilesUnchanged {
				value.Files = nil
			}
			if owned.AutomationRunsUnchanged {
				value.AutomationRuns = nil
			}
			copied := contracts.CloneSnapshot(value)
			owned.Snapshot = &copied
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
			if files {
				l.seen.files = f.current.files
			}
			if automations {
				l.seen.automations = f.current.automations
			}
		default:
			f.refresh(state)
			for len(l.events) > 0 {
				select {
				case <-l.events:
				default:
				}
			}
			value := contracts.CloneSnapshot(snapshot(l.ids...))
			l.events <- snapshotEvent(value, l.ids, f.sequence)
			l.seen = f.current
		}
	}
}
