package model

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
)

// Signed thinking belongs to the prefix at the time the assistant answered.
// Hash only model-visible history, before movable cache annotations. A summary,
// a fork with changed instructions or a changed tool set can invalidate replay.
func bindMessagesPrefix(input Request, scope string) (Request, string, error) {
	h := sha256.New()
	var size [8]byte
	var chunk [4096]byte
	field := func(value string) {
		binary.LittleEndian.PutUint64(size[:], uint64(len(value)))
		h.Write(size[:])
		for len(value) > 0 {
			n := copy(chunk[:], value)
			h.Write(chunk[:n])
			value = value[n:]
		}
	}
	field(input.System)
	if len(input.Tools) > 0 {
		if err := json.NewEncoder(h).Encode(input.Tools); err != nil {
			return input, "", err
		}
	}
	cloned := false
	for i, m := range input.History {
		if raw := replayData(m, scope); m.Role == "assistant" && len(raw) != 0 {
			if c := m.Continuation; c.prefix != nil && *c.prefix != hex.EncodeToString(h.Sum(nil)) {
				clean, err := withoutStaleThinking(raw)
				if err != nil {
					return input, "", err
				}
				if clean != nil {
					if !cloned {
						input.History = slices.Clone(input.History)
						cloned = true
					}
					input.History[i].Continuation = &Continuation{scope: scope, data: clean}
					raw = clean
				}
			}
			h.Write(raw)
			continue
		}
		field(m.Role)
		field(m.Text)
		if m.Role == "tool" {
			field(m.CallID)
			if m.IsError {
				field("error")
			} else {
				field("ok")
			}
		}
		for _, image := range m.Images {
			field("image")
			field(image.MIME)
			field(image.DataSHA256())
		}
		for _, call := range m.Calls {
			field("tool_use")
			field(call.ID)
			field(call.Name)
			field(call.Arguments)
		}
	}
	return input, hex.EncodeToString(h.Sum(nil)), nil
}

// Preserve text and tool_use blocks in their original order, including opaque
// tool arguments. The stored history stays intact for other branches.
func withoutStaleThinking(raw json.RawMessage) (json.RawMessage, error) {
	var blocks []json.RawMessage
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, errInvalidContinuation
	}
	keep := blocks[:0]
	for _, block := range blocks {
		var content struct{ Type string }
		if err := json.Unmarshal(block, &content); err != nil {
			return nil, errors.New("invalid model content block")
		}
		if content.Type != "thinking" && content.Type != "redacted_thinking" {
			keep = append(keep, block)
		}
	}
	if len(keep) == len(blocks) {
		return nil, nil
	}
	return json.Marshal(keep)
}
