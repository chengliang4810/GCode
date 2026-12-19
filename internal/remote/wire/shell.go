package wire

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"gcode/internal/contracts"
)

const ShellTailMessages = 20

const ShellSnapshotBytes = 16 << 10

const MessagePageBytes = 128 << 10

const MessagePageLimit = 200

var ErrShellOverBudget = errors.New("shell snapshot exceeds its budget")

var ErrMessageAnchor = errors.New("message page anchor is unknown")

type ShellSnapshot struct {
	SchemaVersion int                            `json:"schemaVersion"`
	Revision      uint64                         `json:"revision"`
	Sequence      uint64                         `json:"sequence"`
	Sessions      []contracts.Session            `json:"sessions"`
	SessionGroups []contracts.SessionGroup       `json:"sessionGroups,omitempty"`
	Messages      map[string][]contracts.Message `json:"messages"`
	Tail          int                            `json:"tail"`
	TailTruncated bool                           `json:"tailTruncated"`
	Lazy          []string                       `json:"lazy"`
}

var shellDomains = []contracts.Domain{contracts.DomainSessions, contracts.DomainSessionGroups, contracts.DomainMessages}

func ShellOf(snapshot contracts.Snapshot, tail int, sequence uint64) (ShellSnapshot, error) {
	if tail <= 0 || tail > ShellTailMessages {
		tail = ShellTailMessages
	}
	lazy := make([]string, 0, len(contracts.AllDomains))
	for _, domain := range contracts.AllDomains {
		if !slices.Contains(shellDomains, domain) {
			lazy = append(lazy, string(domain))
		}
	}
	best := ShellSnapshot{
		SchemaVersion: snapshot.SchemaVersion,
		Revision:      snapshot.Revision,
		Sequence:      sequence,
		Sessions:      snapshot.Sessions,
		SessionGroups: snapshot.SessionGroups,
		Messages:      make(map[string][]contracts.Message),
		TailTruncated: true,
		Lazy:          lazy,
	}
	base, err := best.Bytes()
	if err != nil {
		return ShellSnapshot{}, err
	}
	if base > ShellSnapshotBytes {
		return ShellSnapshot{}, ErrShellOverBudget
	}
	for high, keep := tail, tail; keep > best.Tail; keep = (best.Tail + high + 1) / 2 {
		candidate := best
		candidate.Tail, candidate.TailTruncated = keep, keep < tail
		candidate.Messages = make(map[string][]contracts.Message, len(snapshot.Messages))
		room := ShellSnapshotBytes - base
		for id, list := range snapshot.Messages {
			list = list[max(0, len(list)-keep):]
			for i := range list {
				room -= messagePayloadBytes(&list[i])
			}
			if room < 0 {
				break
			}
			candidate.Messages[id] = list
		}
		if room >= 0 {
			size, err := candidate.Bytes()
			if err != nil {
				return ShellSnapshot{}, err
			}
			if size <= ShellSnapshotBytes {
				best = candidate
				continue
			}
		}
		high = keep - 1
	}
	return best, nil
}

func messagePayloadBytes(m *contracts.Message) int {
	n := len(m.ID)
	for i := range m.Blocks {
		b := &m.Blocks[i]
		n += len(b.Text)
		if t := b.Tool; t != nil {
			n += len(t.Args) + len(t.Output)
			if t.Diff != nil {
				n += len(t.Diff.OldContent) + len(t.Diff.NewContent)
			}
		}
		if b.Artifact != nil {
			n += len(b.Artifact.Source)
		}
	}
	return n
}

type jsonByteCount int

func (n *jsonByteCount) Write(p []byte) (int, error) {
	*n += jsonByteCount(len(p))
	return len(p), nil
}

func (s ShellSnapshot) Bytes() (int, error) {
	var size jsonByteCount
	err := json.NewEncoder(&size).Encode(&s)
	return int(size), err
}

type MessagePage struct {
	SessionID string              `json:"sessionId"`
	Revision  uint64              `json:"revision"`
	Sequence  uint64              `json:"sequence"`
	Messages  []contracts.Message `json:"messages"`
	Total     int                 `json:"total"`
	After     string              `json:"after,omitempty"`
	NextAfter string              `json:"nextAfter,omitempty"`
	HasMore   bool                `json:"hasMore"`
}

func MessagePageOf(messages []contracts.Message, after string, limit int, sessionID string, revision, sequence uint64) (MessagePage, error) {
	limit = min(max(limit, 1), MessagePageLimit)
	start := 0
	if after != "" {
		index := messageIndex(messages, after)
		if index < 0 {
			return MessagePage{}, fmt.Errorf("%w: %s", ErrMessageAnchor, after)
		}
		start = index + 1
	}
	page := MessagePage{
		SessionID: sessionID,
		Revision:  revision,
		Sequence:  sequence,
		Messages:  []contracts.Message{},
		After:     after,
		Total:     len(messages),
	}
	var bodies, envelope jsonByteCount
	bodyEncoder, headerEncoder := json.NewEncoder(&bodies), json.NewEncoder(&envelope)
	end := start
	for end < len(messages) && end-start < limit {
		message := &messages[end]
		if end > start && messagePayloadBytes(message) > MessagePageBytes-int(bodies) {
			break
		}
		if err := bodyEncoder.Encode(message); err != nil {
			return MessagePage{}, err
		}
		page.NextAfter, page.HasMore = message.ID, end+1 < len(messages)
		envelope = 0
		if err := headerEncoder.Encode(&page); err != nil {
			return MessagePage{}, err
		}
		if bodies-1+envelope > MessagePageBytes {
			end = max(end, start+1) // even an oversized first message must advance the anchor
			break
		}
		end++
	}
	if end > start {
		page.Messages = slices.Clone(messages[start:end])
		page.NextAfter = messages[end-1].ID
	}
	page.HasMore = end < len(messages)
	return page, nil
}
