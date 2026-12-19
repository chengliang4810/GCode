package tree

import (
	"encoding/json"
	"errors"
	"unicode/utf8"
)

const minDeltaBytes = 4096

func messageTail(values []json.RawMessage) json.RawMessage {
	if len(values) == 0 {
		return nil
	}
	last := values[len(values)-1]
	if len(last) < minDeltaBytes || len(last) > 16<<20 {
		return nil
	}
	return last
}

// Progress saves usually extend one block in the last assistant message.
func (e *entry) shorten(previous json.RawMessage) {
	current := e.Value
	n := min(len(previous), len(current))
	if n < minDeltaBytes {
		return
	}
	p, s := 0, 0
	for p < n && previous[p] == current[p] {
		p++
	}
	for p > 0 && p < len(current) && !utf8.RuneStart(current[p]) {
		p--
	}
	for s < n-p && previous[len(previous)-1-s] == current[len(current)-1-s] {
		s++
	}
	for s > 0 && !utf8.RuneStart(current[len(current)-s]) {
		s--
	}
	if p+s < minDeltaBytes {
		return
	}
	part, _ := json.Marshal(string(current[p : len(current)-s]))
	if len(part) >= len(current) {
		return
	}
	e.Prefix, e.Suffix, e.Value = p, s, part
}

func (e entry) expand(previous json.RawMessage) (json.RawMessage, error) {
	if e.Prefix < 0 || e.Suffix < 0 || e.Prefix > len(previous) || e.Suffix > len(previous)-e.Prefix {
		return nil, errors.New("invalid message delta bounds")
	}
	var part string
	if err := json.Unmarshal(e.Value, &part); err != nil {
		return nil, err
	}
	full := make([]byte, 0, e.Prefix+len(part)+e.Suffix)
	full = append(full, previous[:e.Prefix]...)
	full = append(full, part...)
	full = append(full, previous[len(previous)-e.Suffix:]...)
	return full, nil
}
