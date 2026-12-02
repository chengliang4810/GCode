package engine

import (
	"encoding/json"
	"errors"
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
	bytes        int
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

// Completed messages reuse their encoding. Frozen comparison values detect
// in-place changes; each record still commits as a complete checksummed file.
func (e *Engine) marshalSessionRecord(disk sessionDisk) ([]byte, error) {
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
	messages, err := encodeMessageParts(disk.Messages, &cache.messages, cache, cloneDisplayMessage)
	if err != nil {
		return nil, err
	}
	history, err := encodeMessageParts(disk.History, &cache.history, cache, cloneExecutionMessage)
	if err != nil {
		return nil, err
	}
	context := disk.Context
	if disk.ContextFromHistory {
		context = nil
	}
	executionContext, err := encodeMessageParts(context, &cache.context, cache, cloneExecutionMessage)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(header)+messages.size+history.size+executionContext.size+64)
	out = append(out, header[:len(header)-1]...)
	out = append(out, `,"messages":`...)
	out = messages.appendTo(out)
	out = append(out, `,"history":`...)
	out = history.appendTo(out)
	if !disk.ContextFromHistory {
		out = append(out, `,"context":`...)
		out = executionContext.appendTo(out)
	}
	return append(out, '}'), nil
}

func decodeSessionRecord(data []byte, disk *sessionDisk) error {
	if err := json.Unmarshal(data, disk); err != nil {
		return err
	}
	if disk.ContextFromHistory {
		if disk.Context != nil || disk.History == nil {
			return errors.New("invalid shared conversation context")
		}
		disk.Context = model.CloneMessages(disk.History)
		disk.ContextFromHistory = false
	}
	return disk.unpackChangeTexts()
}

type messageEncodingParts struct {
	chunks [][]byte
	size   int
	null   bool
}

func (p messageEncodingParts) appendTo(out []byte) []byte {
	if p.null {
		return append(out, "null"...)
	}
	out = append(out, '[')
	for i, chunk := range p.chunks {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, chunk...)
	}
	return append(out, ']')
}

func cloneDisplayMessage(message contracts.Message) contracts.Message {
	return message.Clone()
}
func cloneExecutionMessage(message model.Message) model.Message {
	return model.CloneMessages([]model.Message{message})[0]
}

func encodeMessageParts[T any](source []T, cache *encodedMessages[T], owner *sessionEncoding, clone func(T) T) (messageEncodingParts, error) {
	parts := messageEncodingParts{null: source == nil}
	match := 0
	for match < len(source) && match < len(cache.entries) && reflect.DeepEqual(&source[match], &cache.entries[match].value) {
		match++
	}
	for _, entry := range cache.entries[match:] {
		owner.bytes -= len(entry.data)
		owner.weight -= entry.cost
		owner.entries--
	}
	clear(cache.entries[match:])
	cache.entries = cache.entries[:match]
	parts.chunks = make([][]byte, 0, match+2)
	for i := range match {
		parts.chunks = append(parts.chunks, cache.entries[i].data)
		parts.size += len(cache.entries[i].data) + 1
	}
	for i := match; i < len(source); i++ {
		data, err := json.Marshal(source[i])
		if err != nil {
			return parts, err
		}
		frozen := clone(source[i])
		cost := len(data) + 2*int(reflect.TypeFor[encodedMessage[T]]().Size()) + ownedEncodingBytes(reflect.ValueOf(&frozen).Elem(), make(map[uintptr]bool))
		if owner.weight+cost > sessionEncodingLimit || owner.entries >= sessionEncodingEntries {
			// Encode an uncached tail in one pass. Per-message allocation on every
			// save would make an exhausted cache slower than the standard encoder.
			parts.chunks = append(parts.chunks, data)
			parts.size += len(data) + 1
			if i+1 == len(source) {
				break
			}
			tail, err := json.Marshal(source[i+1:])
			if err != nil {
				return parts, err
			}
			if len(tail) > 2 {
				parts.chunks = append(parts.chunks, tail[1:len(tail)-1])
				parts.size += len(tail)
			}
			break
		}
		cache.entries = append(cache.entries, encodedMessage[T]{value: frozen, data: data, cost: cost})
		owner.bytes += len(data)
		owner.weight += cost
		owner.entries++
		parts.chunks = append(parts.chunks, data)
		parts.size += len(data) + 1
	}
	return parts, nil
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
