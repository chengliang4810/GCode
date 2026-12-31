package model

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// Continuation retains adapter-owned replay data. Callers may persist or clone it,
// but only the model layer interprets it and checks the target before replay.
type Continuation struct {
	scope string
	data  json.RawMessage
	// Only Messages continuations with signed or redacted reasoning need a prefix.
	prefix *string
}

type storedContinuation struct {
	Scope  string          `json:"scope"`
	Data   json.RawMessage `json:"data"`
	Prefix *string         `json:"prefix,omitempty"`
}

func (c Continuation) MarshalJSON() ([]byte, error) {
	return json.Marshal(storedContinuation{Scope: c.scope, Data: c.data, Prefix: c.prefix})
}

func (c *Continuation) UnmarshalJSON(data []byte) error {
	var stored storedContinuation
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}
	c.scope, c.data, c.prefix = stored.Scope, stored.Data, stored.Prefix
	return nil
}

func continuationScope(provider Provider, selected Model) string {
	// Keep credentials out of persisted data while separating account changes too.
	data, _ := json.Marshal([]string{
		provider.ID, string(provider.Protocol), provider.BaseURL, provider.APIKey, selected.ID,
	})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func replayData(message Message, scope string) json.RawMessage {
	if message.Continuation == nil || message.Continuation.scope != scope {
		return nil
	}
	return message.Continuation.data
}

// CloneMessages gives workers independent ownership of execution history,
// including opaque adapter state.
func CloneMessages(history []Message) []Message {
	out := slices.Clone(history)
	for i := range out {
		out[i].Listings = slices.Clone(out[i].Listings)
		out[i].InputIDs = slices.Clone(out[i].InputIDs)
		out[i].ReadFiles = slices.Clone(out[i].ReadFiles)
		out[i].ModifiedFiles = slices.Clone(out[i].ModifiedFiles)
		out[i].Calls = slices.Clone(out[i].Calls)
		out[i].Images = slices.Clone(out[i].Images)
		out[i].ImageRefs = slices.Clone(out[i].ImageRefs)
		if c := out[i].Continuation; c != nil {
			clone := *c
			clone.data = bytes.Clone(c.data)
			if c.prefix != nil {
				prefix := *c.prefix
				clone.prefix = &prefix
			}
			out[i].Continuation = &clone
		}
		if usage := out[i].ContextUsage; usage != nil {
			copy := *usage
			out[i].ContextUsage = &copy
		}
	}
	return out
}
