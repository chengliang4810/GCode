package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/tree"
	"gcode/internal/storage"
)

type journalRevision struct {
	position storage.JournalPosition
	revision tree.Revision
}

type journalFork struct {
	sessionID string
	nodeID    string
}

type journalNavigation struct {
	nodeID   string
	revision tree.Revision
}

const sessionEncodingLimit = 16 << 20
const CacheCapacity = 4
const sessionEncodingEntries = 4096

type encodedMessage[T any] struct {
	value T
	row   tree.EncodedRow
	cost  int
}
type encodedMessages[T any] struct{ entries []encodedMessage[T] }
type sessionEncoding struct {
	messages     encodedMessages[contracts.Message]
	history      encodedMessages[model.Message]
	context      encodedMessages[model.Message]
	journal      journalRevision
	imageDigests map[string]imageBlob
	weight       int
	entries      int
	used         uint64
}
type sessionEncodingStore struct {
	sessions   map[string]*sessionEncoding
	clock      uint64
	forks      map[string]journalFork
	navigation map[string]journalNavigation
}

func (s *sessionEncodingStore) session(id string) *sessionEncoding {
	if s.sessions == nil {
		s.sessions = make(map[string]*sessionEncoding)
	}
	s.clock++
	if entry := s.sessions[id]; entry != nil {
		entry.used = s.clock
		return entry
	}
	if len(s.sessions) >= CacheCapacity {
		var oldest string
		stamp := ^uint64(0)
		for id, entry := range s.sessions {
			if entry.used < stamp {
				oldest, stamp = id, entry.used
			}
		}
		delete(s.sessions, oldest)
	}
	entry := &sessionEncoding{used: s.clock}
	s.sessions[id] = entry
	return entry
}

func (e *Repository) recordEncoding(id string) *sessionEncoding {
	if e.encoding == nil {
		e.encoding = &sessionEncodingStore{}
	}
	return e.encoding.session(id)
}

func (e *Repository) encodeSessionJournal(disk Record, prior tree.Revision, fork journalFork, nodeID string) (*tree.Batch, tree.Revision, error) {
	cache := e.recordEncoding(disk.SessionID)
	disk.packChangeTexts()
	tail := 0
	for tail < min(len(disk.History), len(disk.Context)) && reflect.DeepEqual(&disk.History[len(disk.History)-tail-1], &disk.Context[len(disk.Context)-tail-1]) {
		tail++
	}
	prefix := disk.Context[:len(disk.Context)-tail]
	if tail > 0 && len(prefix) == 0 {
		prefix = nil
	}
	batch := tree.Begin(tree.Header{ID: disk.SessionID, RootID: disk.RootID, Timestamp: disk.Session.CreatedAt, CWD: disk.Session.CWD, ParentSession: fork.sessionID, ParentEntry: fork.nodeID}, prior, nodeID)
	enc := sessionEncoder{batch: batch}
	enc.scalar("session_info", disk.Session)
	enc.scalar("prompt", disk.Prompt)
	enc.scalar("usage", disk.ContextUsage)
	enc.scalar("history_tail", tail)
	encodeRows(&enc, "file_text", disk.ChangeTexts)
	encodeRows(&enc, "change", disk.Changes)
	encodeRows(&enc, "run", disk.Runs)
	encodeRows(&enc, "request", disk.Attempts)
	encodeRows(&enc, "queue", disk.Queue)
	encodeRows(&enc, "terminal", disk.Terminals)
	cache.history.encode(&enc, cache, tree.History, disk.History, cloneExecutionMessage)
	cache.context.encode(&enc, cache, "context", prefix, cloneExecutionMessage)
	cache.messages.encode(&enc, cache, tree.Message, disk.Messages, contracts.Message.Clone)
	if enc.err != nil {
		return nil, tree.Revision{}, enc.err
	}
	return batch, batch.Finish(), nil
}

type sessionEncoder struct {
	batch *tree.Batch
	err   error
}

func (enc *sessionEncoder) scalar(kind string, value any) {
	if enc.err != nil {
		return
	}
	data, err := json.Marshal(value)
	if err != nil {
		enc.err = err
		return
	}
	enc.batch.Set(kind, []json.RawMessage{data})
}

func encodeRows[T any](enc *sessionEncoder, kind string, values []T) {
	if enc.err != nil || values == nil {
		enc.batch.Set(kind, nil)
		return
	}
	rows := make([]json.RawMessage, len(values))
	for i := range values {
		rows[i], enc.err = json.Marshal(&values[i])
		if enc.err != nil {
			return
		}
	}
	enc.batch.Set(kind, rows)
}

func (cache *encodedMessages[T]) encode(enc *sessionEncoder, owner *sessionEncoding, kind string, source []T, clone func(T) T) {
	if enc.err != nil {
		return
	}
	match := 0
	for match < len(source) && match < len(cache.entries) && reflect.DeepEqual(&source[match], &cache.entries[match].value) {
		match++
	}
	cache.trim(owner, match)
	if source == nil {
		enc.batch.Set(kind, nil)
		return
	}
	var uncached []tree.EncodedRow
	for i := match; i < len(source); i++ {
		data, err := json.Marshal(&source[i])
		if err != nil {
			enc.err = err
			return
		}
		row := tree.NewEncodedRow(data)
		if i == len(cache.entries) && owner.entries < sessionEncodingEntries && owner.weight+len(data) <= sessionEncodingLimit {
			frozen := clone(source[i])
			cost := len(data) + 2*int(reflect.TypeFor[encodedMessage[T]]().Size()) + ownedEncodingBytes(reflect.ValueOf(&frozen).Elem(), make(map[uintptr]bool))
			// Message.Clone bounds annotations. A clipped key cannot identify the original JSON.
			if owner.weight+cost <= sessionEncodingLimit && reflect.DeepEqual(&frozen, &source[i]) {
				cache.entries = append(cache.entries, encodedMessage[T]{value: frozen, row: row, cost: cost})
				owner.weight += cost
				owner.entries++
				continue
			}
		}
		if uncached == nil {
			uncached = make([]tree.EncodedRow, 0, len(source)-i)
		}
		uncached = append(uncached, row)
	}
	enc.batch.SetRows(kind, len(source), func(i int) tree.EncodedRow {
		if i < len(cache.entries) {
			return cache.entries[i].row
		}
		return uncached[i-len(cache.entries)]
	})
}

func RestoreJournal(j *tree.Journal, head string) (Record, tree.Revision, error) {
	rows, rev, err := j.Project(head)
	if err != nil {
		return Record{}, tree.Revision{}, err
	}
	d := Record{SessionID: j.Header.ID, RootID: j.Header.RootID}
	var tail int
	dec := sessionDecoder{rows: rows}
	dec.scalar("session_info", &d.Session)
	dec.scalar("prompt", &d.Prompt)
	dec.scalar("usage", &d.ContextUsage)
	dec.scalar("history_tail", &tail)
	decodeRows(&dec, tree.Message, &d.Messages)
	decodeRows(&dec, tree.History, &d.History)
	decodeRows(&dec, "context", &d.Context)
	decodeRows(&dec, "file_text", &d.ChangeTexts)
	decodeRows(&dec, "change", &d.Changes)
	decodeRows(&dec, "run", &d.Runs)
	decodeRows(&dec, "request", &d.Attempts)
	decodeRows(&dec, "queue", &d.Queue)
	decodeRows(&dec, "terminal", &d.Terminals)
	if dec.err != nil {
		return Record{}, tree.Revision{}, dec.err
	}
	if len(rows) != 0 {
		return Record{}, tree.Revision{}, errors.New("unknown session journal record")
	}
	if d.Session.ID != d.SessionID || d.Session.StorageRootID != d.RootID {
		return Record{}, tree.Revision{}, errors.New("conversation storage identity does not match its index")
	}
	if tail < 0 || tail > len(d.History) {
		return Record{}, tree.Revision{}, errors.New("invalid session context reference")
	}
	if tail > 0 {
		d.Context = append(d.Context, model.CloneMessages(d.History[len(d.History)-tail:])...)
	}
	d.shareMessageText()
	if err := d.unpackChangeTexts(); err != nil {
		return Record{}, tree.Revision{}, err
	}
	return d, rev, nil
}

type sessionDecoder struct {
	rows tree.State
	err  error
}

func (d *sessionDecoder) scalar(kind string, dst any) {
	if d.err != nil {
		return
	}
	if len(d.rows[kind]) != 1 {
		d.err = fmt.Errorf("invalid %s session entry", kind)
		return
	}
	d.err = json.Unmarshal(d.rows[kind][0], dst)
	delete(d.rows, kind)
}

func decodeRows[T any](d *sessionDecoder, kind string, dst *[]T) {
	if d.err != nil {
		return
	}
	values := d.rows[kind]
	delete(d.rows, kind)
	if values == nil {
		return
	}
	out := make([]T, len(values))
	const parallelRowBytes = 1 << 20
	for i := 0; i < len(values); i++ {
		if i+1 < len(values) && min(len(values[i]), len(values[i+1])) >= parallelRowBytes {
			d.err = decodePair(values[i], &out[i], values[i+1], &out[i+1])
			i++
		} else {
			d.err = tree.DecodeValue(values[i], &out[i])
		}
		if d.err != nil {
			return
		}
	}
	*dst = out
}

// Join both reads before publishing results and report errors in journal order.
func decodePair(first []byte, a any, second []byte, b any) error {
	var wg sync.WaitGroup
	var secondErr error
	wg.Go(func() { secondErr = tree.DecodeValue(second, b) })
	err := tree.DecodeValue(first, a)
	wg.Wait()
	if err != nil {
		return err
	}
	return secondErr
}

// JSON decoding gives display, history and context separate copies of the
// same text. Share only immutable strings, and discard the lookup on return.
func (disk *Record) shareMessageText() {
	seen := make(map[string]string)
	share := func(text *string) {
		if len(*text) < 256 {
			return
		}
		if existing, ok := seen[*text]; ok {
			*text = existing
		} else {
			seen[*text] = *text
		}
	}
	for _, message := range disk.Messages {
		for i := range message.Blocks {
			block := &message.Blocks[i]
			share(&block.Text)
			if block.Tool != nil {
				share(&block.Tool.Args)
				share(&block.Tool.Output)
			}
		}
	}
	for _, messages := range [][]model.Message{disk.History, disk.Context} {
		for i := range messages {
			message := &messages[i]
			share(&message.Text)
			share(&message.SourceText)
			share(&message.Reasoning)
			for j := range message.Calls {
				share(&message.Calls[j].Arguments)
			}
		}
	}
}

func cloneExecutionMessage(message model.Message) model.Message {
	return model.CloneMessages([]model.Message{message})[0]
}

func (cache *encodedMessages[T]) trim(owner *sessionEncoding, keep int) {
	for _, entry := range cache.entries[keep:] {
		owner.weight -= entry.cost
		owner.entries--
	}
	clear(cache.entries[keep:])
	cache.entries = cache.entries[:keep]
}

// Count frozen nested storage and retained strings as well as encoded bytes.
// Time values share immutable location tables rather than cloning those tables.
func ownedEncodingBytes(v reflect.Value, seen map[uintptr]bool) int {
	if !v.IsValid() || v.Type() == reflect.TypeFor[time.Time]() {
		return 0
	}
	switch v.Kind() {
	case reflect.String:
		return v.Len()
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return 0
		}
		seen[v.Pointer()] = true
		return int(v.Type().Elem().Size()) + 32 + ownedEncodingBytes(v.Elem(), seen)
	case reflect.Interface:
		if v.IsNil() {
			return 0
		}
		return int(v.Elem().Type().Size()) + ownedEncodingBytes(v.Elem(), seen)
	case reflect.Slice:
		if v.IsNil() {
			return 0
		}
		cost := v.Cap()*int(v.Type().Elem().Size()) + 32
		kind := v.Type().Elem().Kind()
		if kind >= reflect.Bool && kind <= reflect.Complex128 {
			return cost
		}
		for i := 0; i < v.Len(); i++ {
			cost += ownedEncodingBytes(v.Index(i), seen)
		}
		return cost
	case reflect.Array, reflect.Struct:
		cost := 0
		if v.Kind() == reflect.Array {
			for i := 0; i < v.Len(); i++ {
				cost += ownedEncodingBytes(v.Index(i), seen)
			}
		} else {
			for i := 0; i < v.NumField(); i++ {
				cost += ownedEncodingBytes(v.Field(i), seen)
			}
		}
		return cost
	case reflect.Map:
		cost := v.Len() * (int(v.Type().Key().Size()+v.Type().Elem().Size()) + 64)
		iterator := v.MapRange()
		for iterator.Next() {
			cost += ownedEncodingBytes(iterator.Key(), seen) + ownedEncodingBytes(iterator.Value(), seen)
		}
		return cost
	}
	return 0
}

func (e *Repository) Navigate(sessionID, nodeID string, revision tree.Revision) func() {
	e.recordEncoding(sessionID)
	encoding := e.encoding
	if encoding.navigation == nil {
		encoding.navigation = make(map[string]journalNavigation)
	}
	encoding.navigation[sessionID] = journalNavigation{nodeID: nodeID, revision: revision}
	return func() { delete(encoding.navigation, sessionID) }
}
func (e *Repository) fork(sessionID, parentID, nodeID string) {
	e.recordEncoding(sessionID)
	store := e.encoding
	if store.forks == nil {
		store.forks = make(map[string]journalFork)
	}
	store.forks[sessionID] = journalFork{parentID, nodeID}
}
func (e *Repository) Evict(sessionID string) {
	delete(e.Attempts, sessionID)
	if enc := e.encoding; enc != nil {
		delete(enc.sessions, sessionID)
		delete(enc.forks, sessionID)
		delete(enc.navigation, sessionID)
	}
}
func (e *Repository) Cached(sessionID string) bool {
	return e.encoding != nil && e.encoding.sessions[sessionID] != nil
}
