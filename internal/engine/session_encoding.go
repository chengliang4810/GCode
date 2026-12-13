package engine

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// Charge encoded bytes and a conservative allowance for frozen nested values.
// An item cap also bounds slice/struct overhead for tiny messages.
const sessionEncodingLimit = 16 << 20
const sessionEncodingSlots = 4
const sessionEncodingEntries = 4096

type encodedMessage[T any] struct {
	value T
	data  []byte
	cost  int
}
type encodedMessages[T any] struct{ entries []encodedMessage[T] }
type sessionEncoding struct {
	messages     encodedMessages[contracts.Message]
	history      encodedMessages[model.Message]
	context      encodedMessages[model.Message]
	imageDigests map[string]imageBlob
	weight       int
	entries      int
	used         uint64
}
type sessionEncodingStore struct {
	sessions map[string]*sessionEncoding
	clock    uint64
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
	if len(s.sessions) >= sessionEncodingSlots {
		var oldest string
		var stamp uint64 = ^uint64(0)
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

func (e *Engine) recordEncoding(id string) *sessionEncoding {
	if e.performance.encoding == nil {
		e.performance.encoding = &sessionEncodingStore{}
	}
	return e.performance.encoding.session(id)
}

// Reuse encoded messages for both the content address and the atomic write.
// The record can be larger than the encoding cache; never join its parts.
type sessionRecord [][]byte

func (record sessionRecord) checksum() (sum [sha256.Size]byte) {
	h := sha256.New()
	for _, part := range record {
		h.Write(part)
	}
	h.Sum(sum[:0])
	return sum
}

func (record sessionRecord) write(w io.Writer) error {
	const maxBuffer = 32 << 10
	size := 0
	for _, part := range record {
		size += len(part)
		if size >= maxBuffer {
			break
		}
	}
	out := bufio.NewWriterSize(w, min(size, maxBuffer))
	for _, part := range record {
		if _, err := out.Write(part); err != nil {
			return err
		}
	}
	return out.Flush()
}

func (e *Engine) encodeSessionRecord(disk sessionDisk) (sessionRecord, error) {
	cache := e.recordEncoding(disk.SessionID)
	disk.packChangeTexts()
	disk.ContextFromHistory = len(disk.History) > 0 && reflect.DeepEqual(disk.History, disk.Context)
	metadata := struct {
		*sessionDisk
		Messages *json.RawMessage `json:"messages,omitempty"`
		History  *json.RawMessage `json:"history,omitempty"`
		Context  *json.RawMessage `json:"context,omitempty"`
	}{sessionDisk: &disk}
	header, err := json.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	count := len(disk.Messages) + len(disk.History)
	if !disk.ContextFromHistory {
		count += len(disk.Context)
	}
	parts := make(sessionRecord, 0, 2*min(count, sessionEncodingEntries)+16)
	parts = append(parts, header[:len(header)-1], []byte(`,"messages":`))
	if err := cache.messages.encode(&parts, cache, disk.Messages, contracts.Message.Clone); err != nil {
		return nil, err
	}
	parts = append(parts, []byte(`,"history":`))
	if err := cache.history.encode(&parts, cache, disk.History, cloneExecutionMessage); err != nil {
		return nil, err
	}
	if disk.ContextFromHistory {
		cache.context.trim(cache, 0)
	} else {
		parts = append(parts, []byte(`,"context":`))
		if err := cache.context.encode(&parts, cache, disk.Context, cloneExecutionMessage); err != nil {
			return nil, err
		}
	}
	return append(parts, []byte("}")), nil
}

func decodeSessionRecord(data []byte, disk *sessionDisk) error {
	if err := json.Unmarshal(data, disk); err != nil {
		return err
	}
	disk.shareMessageText()
	if disk.ContextFromHistory {
		if disk.Context != nil || disk.History == nil {
			return errors.New("invalid shared conversation context")
		}
		disk.Context = model.CloneMessages(disk.History)
		disk.ContextFromHistory = false
	}
	return disk.unpackChangeTexts()
}

// JSON decoding gives display, history and context separate copies of the
// same text. Share only immutable strings, and discard the lookup on return.
func (disk *sessionDisk) shareMessageText() {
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

func (cache *encodedMessages[T]) encode(parts *sessionRecord, owner *sessionEncoding, source []T, clone func(T) T) error {
	match := 0
	for match < len(source) && match < len(cache.entries) && reflect.DeepEqual(&source[match], &cache.entries[match].value) {
		match++
	}
	cache.trim(owner, match)
	if source == nil {
		*parts = append(*parts, []byte("null"))
		return nil
	}
	out := append(*parts, []byte("["))
	comma := []byte(",")
	for i := range source {
		if i > 0 {
			out = append(out, comma)
		}
		if i < match {
			out = append(out, cache.entries[i].data)
			continue
		}
		data, err := json.Marshal(source[i])
		if err != nil {
			return err
		}
		out = append(out, data)
		frozen := clone(source[i])
		cost := len(data) + 2*int(reflect.TypeFor[encodedMessage[T]]().Size()) + ownedEncodingBytes(reflect.ValueOf(&frozen).Elem(), make(map[uintptr]bool))
		if owner.weight+cost > sessionEncodingLimit || owner.entries >= sessionEncodingEntries {
			// Encode an uncached tail in one pass. Per-message allocation on every
			// save would make an exhausted cache slower than the standard encoder.
			if i+1 == len(source) {
				break
			}
			tail, err := json.Marshal(source[i+1:])
			if err != nil {
				return err
			}
			out = append(out, comma, tail[1:len(tail)-1])
			break
		}
		cache.entries = append(cache.entries, encodedMessage[T]{value: frozen, data: data, cost: cost})
		owner.weight += cost
		owner.entries++
	}
	*parts = append(out, []byte("]"))
	return nil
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
