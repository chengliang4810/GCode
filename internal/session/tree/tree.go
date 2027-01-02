package tree

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
)

const (
	version  = 1
	root     = "session"
	commit   = "commit"
	navigate = "navigate"
	Message  = "message"
	History  = "history"
)

type Header struct {
	Type          string    `json:"type"`
	Version       int       `json:"version"`
	ID            string    `json:"id"`
	RootID        string    `json:"rootId"`
	Timestamp     time.Time `json:"timestamp"`
	CWD           string    `json:"cwd"`
	ParentSession string    `json:"parentSession,omitempty"`
	ParentEntry   string    `json:"parentEntry,omitempty"`
}

type Node struct {
	ID        string    `json:"id"`
	ParentID  string    `json:"parentId"`
	Role      string    `json:"role"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

type View struct {
	SessionID string `json:"sessionId"`
	LeafID    string `json:"leafId"`
	Nodes     []Node `json:"nodes"`
}

type entry struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	ParentID  string          `json:"parentId"`
	Timestamp time.Time       `json:"timestamp"`
	Index     int             `json:"index,omitempty"`
	Cut       bool            `json:"cut,omitempty"`
	Prefix    int             `json:"prefix,omitempty"`
	Suffix    int             `json:"suffix,omitempty"`
	Value     json.RawMessage `json:"value,omitempty"`
}

type Journal struct {
	Header  Header
	entries []entry
	index   map[string]int
}

type State map[string][]json.RawMessage

var readOptions = jsonv2.JoinOptions(json.DefaultOptionsV1(), json.ReportErrorsWithLegacySemantics(false))

// DecodeValue reads one journal value without a separate syntax scan.
// The destination must be private to the read and discarded on failure.
func DecodeValue(data []byte, dst any) error {
	return jsonv2.Unmarshal(data, dst, readOptions)
}

type Revision struct {
	Head        string
	sums        map[string][][sha256.Size]byte
	lastMessage json.RawMessage
}

type Batch struct {
	origin  Header
	entries []entry
	time    time.Time
	prior   Revision
	next    Revision
}

func Begin(origin Header, previous Revision, selectID string) *Batch {
	origin.Type, origin.Version = root, version
	b := &Batch{
		origin: origin, time: time.Now().UTC(), prior: previous,
		next: Revision{Head: previous.Head, sums: make(map[string][][sha256.Size]byte)},
	}
	if selectID != "" {
		value, _ := json.Marshal(selectID)
		b.add(navigate, 0, value)
	}
	return b
}

func (b *Batch) add(kind string, index int, value json.RawMessage) {
	id := rand.Text()
	b.entries = append(b.entries, entry{
		Type: kind, ID: id, ParentID: b.next.Head, Timestamp: b.time,
		Index: index, Cut: value == nil && kind != commit, Value: value,
	})
	b.next.Head = id
}

// EncodedRow keeps a fingerprint with immutable JSON, independent of the revision
// it will be compared against after a retry or a branch change.
type EncodedRow struct {
	data json.RawMessage
	sum  [sha256.Size]byte
}

func NewEncodedRow(data json.RawMessage) EncodedRow {
	return EncodedRow{data: data, sum: sha256.Sum256(data)}
}

func (b *Batch) Set(kind string, values []json.RawMessage) {
	if values != nil {
		b.SetRows(kind, len(values), func(i int) EncodedRow { return NewEncodedRow(values[i]) })
		return
	}
	// A null collection and an empty collection are distinct for projected state.
	if b.prior.sums[kind] != nil {
		b.add(kind, -1, nil)
	}
	b.next.sums[kind] = nil
	if kind == Message {
		b.next.lastMessage = nil
	}
}

func (b *Batch) SetRows(kind string, count int, at func(int) EncodedRow) {
	previous := b.prior.sums[kind]
	if count < len(previous) || previous == nil && count == 0 {
		b.add(kind, count, nil)
	}
	hashes := previous
	shared := previous != nil && count == len(previous)
	if !shared {
		hashes = make([][sha256.Size]byte, count)
	}
	var last json.RawMessage
	for i := range count {
		row := at(i)
		last = row.data
		if i >= len(previous) || row.sum != previous[i] {
			if shared {
				hashes = slices.Clone(previous)
				shared = false
			}
			b.add(kind, i, row.data)
		}
		if !shared {
			hashes[i] = row.sum
		}
	}
	b.next.sums[kind] = hashes
	if kind == Message {
		b.next.lastMessage = messageTail(last)
	}
}

func (b *Batch) References(value string, kinds ...string) bool {
	for _, row := range b.entries {
		if slices.Contains(kinds, row.Type) && bytes.Contains(row.Value, []byte(value)) {
			return true
		}
	}
	return false
}

func (b *Batch) Finish() Revision {
	if len(b.entries) > 0 {
		b.add(commit, 0, nil)
	}
	return b.next
}

func (b *Batch) Changed() bool { return len(b.entries) != 0 }

func (b *Batch) Write(w io.Writer) error {
	out := bufio.NewWriterSize(w, 32<<10)
	encoder := json.NewEncoder(out)
	if b.prior.Head == "" {
		if err := encoder.Encode(b.origin); err != nil {
			return err
		}
	}
	for i := range b.entries {
		row := b.entries[i]
		if row.Type == Message && !row.Cut && row.Index == len(b.prior.sums[Message])-1 && len(b.prior.sums[Message]) == len(b.next.sums[Message]) {
			row.shorten(b.prior.lastMessage)
		}
		if err := encoder.Encode(&row); err != nil {
			return err
		}
	}
	return out.Flush()
}

type Decoder struct {
	sessionID, rootID string
	journal           Journal
	partial           []byte
}

func NewDecoder(sessionID, rootID string) *Decoder {
	return &Decoder{sessionID: sessionID, rootID: rootID, journal: Journal{index: make(map[string]int)}}
}

func (d *Decoder) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		line, rest, ok := bytes.Cut(p, []byte{'\n'})
		if !ok {
			d.partial = append(d.partial, p...)
			break
		}
		if len(d.partial) != 0 {
			line = append(d.partial, line...)
			d.partial = line[:0]
			if cap(d.partial) > 256<<10 {
				d.partial = nil
			}
		}
		if err := d.consume(line); err != nil {
			return n - len(p), err
		}
		p = rest
	}
	return n, nil
}

func (d *Decoder) consume(line []byte) error {
	j := &d.journal
	if j.Header.Type == "" {
		if err := json.Unmarshal(line, &j.Header); err != nil {
			return err
		}
		if j.Header.Type != root || j.Header.Version != version || j.Header.ID != d.sessionID || j.Header.RootID != d.rootID {
			return errors.New("session journal identity or version does not match its index")
		}
		return nil
	}
	var e entry
	if err := DecodeValue(line, &e); err != nil {
		return fmt.Errorf("read session journal line %d: %w", len(j.entries)+2, err)
	}
	if _, duplicate := j.index[e.ID]; duplicate || e.ID == "" || e.Type == "" || e.Type == root {
		return errors.New("invalid session journal entry")
	}
	if e.Type == navigate {
		p, ok := j.index[e.ParentID]
		if !ok || j.entries[p].Type != commit || e.Index != 0 || e.Cut {
			return errors.New("invalid session branch point")
		}
	} else if e.ParentID != j.Head() {
		return errors.New("broken session journal parent chain")
	}
	if e.Type == commit {
		if e.Cut || e.Index != 0 || e.Value != nil || e.ParentID == "" {
			return errors.New("invalid session commit")
		}
	} else if e.Cut == (e.Value != nil) || e.Index < -1 || !e.Cut && e.Index < 0 {
		return errors.New("invalid session journal update")
	}
	if (e.Prefix != 0 || e.Suffix != 0) && (e.Type != Message || e.Cut || e.Prefix < 0 || e.Suffix < 0) {
		return errors.New("invalid message delta")
	}
	j.index[e.ID] = len(j.entries)
	j.entries = append(j.entries, e)
	return nil
}

func (d *Decoder) Finish() (*Journal, error) {
	if len(d.partial) > 0 {
		return nil, errors.New("incomplete session journal")
	}
	j := &d.journal
	if len(j.entries) == 0 || j.entries[len(j.entries)-1].Type != commit {
		return nil, errors.New("missing session commit")
	}
	return j, nil
}

func Parse(input []byte, sessionID, rootID string) (*Journal, error) {
	d := NewDecoder(sessionID, rootID)
	if _, err := d.Write(input); err != nil {
		return nil, err
	}
	return d.Finish()
}

func (j *Journal) Head() string {
	if len(j.entries) == 0 {
		return ""
	}
	return j.entries[len(j.entries)-1].ID
}

func (j *Journal) Project(head string) (State, Revision, error) {
	if i, ok := j.index[head]; !ok || j.entries[i].Type != commit {
		return nil, Revision{}, errors.New("session revision not found")
	}
	var path []int
	for id := head; id != ""; {
		i := j.index[id]
		path = append(path, i)
		id = j.entries[i].ParentID
	}
	state := make(State)
	// Only a reconstructed tail is private to this projection. Full rows
	// belong to the journal and may be read by other branches concurrently.
	ownedTail := false
	for _, i := range slices.Backward(path) {
		e := j.entries[i]
		if e.Type == commit || e.Type == navigate {
			continue
		}
		values := state[e.Type]
		if e.Index > len(values) {
			return nil, Revision{}, fmt.Errorf("session journal skips %s rows", e.Type)
		}
		if e.Type == Message && (e.Cut || e.Prefix == 0 && e.Suffix == 0) {
			ownedTail = false
		}
		switch {
		case e.Cut && e.Index < 0:
			values = nil
		case e.Cut:
			values = slices.Clip(values[:e.Index])
			if values == nil {
				values = []json.RawMessage{}
			}
		case e.Prefix != 0 || e.Suffix != 0:
			if e.Index != len(values)-1 {
				return nil, Revision{}, errors.New("invalid message delta position")
			}
			value, err := e.expand(values[e.Index], ownedTail)
			if err != nil {
				return nil, Revision{}, err
			}
			values[e.Index] = value
			ownedTail = true
		case e.Index == len(values):
			values = append(values, e.Value)
		default:
			values[e.Index] = e.Value
		}
		state[e.Type] = values
	}
	rev := Revision{Head: head, sums: make(map[string][][sha256.Size]byte)}
	if messages := state[Message]; len(messages) > 0 {
		rev.lastMessage = messageTail(messages[len(messages)-1])
	}
	for kind, values := range state {
		if values == nil {
			continue
		}
		sums := make([][sha256.Size]byte, len(values))
		for i, value := range values {
			sums[i] = sha256.Sum256(value)
		}
		rev.sums[kind] = sums
	}
	return state, rev, nil
}
