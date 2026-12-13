// Package contracts' first-screen shell: the small answer a remote client asks
// for before it has any state, plus the typed page that carries the transcript
// history the shell leaves out.
package contracts

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// ShellTailMessages is the number of newest transcript messages one shell
// snapshot carries per conversation. The roadmap fixes it at 20 (D-4); the shell
// trims it further when the encoded answer would leave its budget and says so
// with TailTruncated, so this value is a ceiling and never a promise.
const ShellTailMessages = 20

// ShellSnapshotBytes is the encoded ceiling of a shell snapshot, before any
// compression (gates R3 / budgets.shellSnapshotBytes).
const ShellSnapshotBytes = 16 << 10

// MessagePageBytes is the encoded ceiling of one transcript page (budgets
// pageBytes). A page is cut at this size instead of only at its message count.
const MessagePageBytes = 128 << 10

// MessagePageLimit is the largest number of messages one page may carry. The
// count is an explicit request parameter, so a client asking for everything at
// once is refused instead of served a transcript that cannot fit a screen.
const MessagePageLimit = 200

// ErrShellOverBudget reports a host state whose shell cannot fit the shell
// budget even with zero transcript tails. The answer is a typed refusal, never a
// silently oversized body: a client that receives 60 KB while believing it asked
// for a shell has already lost the first-screen guarantee.
var ErrShellOverBudget = errors.New("shell snapshot exceeds its budget")

// ErrMessageAnchor reports a page request whose after anchor names no message of
// the conversation. An unknown anchor is a client bug (or a deleted transcript),
// and guessing "start from the beginning" would hand back a page the caller
// cannot place.
var ErrMessageAnchor = errors.New("message page anchor is unknown")

// ShellSnapshot is the first-screen answer of GET /v1/snapshot?shell=1: the
// conversation list and the newest messages of each transcript, without any lazy
// domain. Everything it leaves out stays fetchable: /v1/state/{domain} for the
// sections named in Lazy, and /v1/state/messages?sessionId=…&limit=…&after=… for
// the rest of a transcript.
//
// The shell shares the snapshot's slices until it is encoded; a caller that
// retains it across core writes must copy the snapshot first (CloneSnapshot).
type ShellSnapshot struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Revision      uint64               `json:"revision"`
	Sequence      uint64               `json:"sequence"`
	Sessions      []Session            `json:"sessions"`
	SessionGroups []SessionGroup       `json:"sessionGroups,omitempty"`
	Messages      map[string][]Message `json:"messages"`
	// Tail is how many newest messages per conversation this shell was trimmed
	// to; a shorter conversation keeps all of its messages.
	Tail int `json:"tail"`
	// TailTruncated reports that the budget forced fewer than ShellTailMessages.
	TailTruncated bool `json:"tailTruncated"`
	// Lazy lists the domains the shell does not carry, in AllPatchDomains order,
	// so a client never has to guess what it is missing.
	Lazy []string `json:"lazy"`
}

// shellDomains are the sections the shell carries. Every other domain is lazy.
var shellDomains = []PatchDomain{DomainSessions, DomainSessionGroups, DomainMessages}

// ShellOf folds a snapshot into its first-screen shell. tail is the requested
// number of newest messages per conversation, clamped to [0, ShellTailMessages];
// zero or less means ShellTailMessages. The result carries fewer messages only
// when the encoded shell would leave budget, and then TailTruncated is set.
// A shell that does not fit even without tails is ErrShellOverBudget.
func ShellOf(snapshot Snapshot, tail int, sequence uint64) (ShellSnapshot, error) {
	if tail <= 0 || tail > ShellTailMessages {
		tail = ShellTailMessages
	}
	lazy := make([]string, 0, len(AllPatchDomains))
	for _, domain := range AllPatchDomains {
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
		Messages:      make(map[string][]Message),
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
	// Try the requested tail first, then bisect only when it does not fit.
	for high, keep := tail, tail; keep > best.Tail; keep = (best.Tail + high + 1) / 2 {
		candidate := best
		candidate.Tail, candidate.TailTruncated = keep, keep < tail
		candidate.Messages = make(map[string][]Message, len(snapshot.Messages))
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

// Large strings alone can rule a message out without allocating an encoding.
// Escaping only expands them; a candidate that passes still needs exact sizing.
func messagePayloadBytes(m *Message) int {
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

// Bytes reports the uncompressed response size, including the encoder newline.
func (s ShellSnapshot) Bytes() (int, error) {
	var size jsonByteCount
	err := json.NewEncoder(&size).Encode(&s)
	return int(size), err
}

// MessagePage is one page of a conversation's transcript. The shell snapshot
// carries only the newest tail, so this is how the older history arrives: the
// page states the revision and sequence it was read at, the total number of
// messages the conversation holds, and where the next page starts.
//
// It is deliberately not a domain value: a page looks like the messages domain
// but holds one slice of it, so writing it into a mirror as the whole domain
// would delete history the client already had.
type MessagePage struct {
	SessionID string    `json:"sessionId"`
	Revision  uint64    `json:"revision"`
	Sequence  uint64    `json:"sequence"`
	Messages  []Message `json:"messages"`
	// Total is how many messages the conversation holds at this revision.
	Total int `json:"total"`
	// After is the anchor this page started after ("" for the first page).
	After string `json:"after,omitempty"`
	// NextAfter is the last message ID in this page. It is the anchor to pass
	// for the next page and remains set on the final page so callers can
	// identify the page tail.
	NextAfter string `json:"nextAfter,omitempty"`
	// HasMore reports whether messages remain after NextAfter.
	HasMore bool `json:"hasMore"`
}

// MessagePageOf selects one page of a conversation transcript in conversation
// order (oldest first). after is an exclusive anchor: "" starts at the oldest
// message, any other value starts after the message with that id. limit is
// clamped to [1, MessagePageLimit]; a page is also cut at MessagePageBytes, and
// it always carries at least one message so an oversized message cannot wedge
// paging forever. The metadata is part of the page while it is sized because
// the remote endpoint writes this value as the final JSON response.
func MessagePageOf(messages []Message, after string, limit int, sessionID string, revision, sequence uint64) (MessagePage, error) {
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
		Messages:  []Message{},
		After:     after,
		Total:     len(messages),
	}
	// Keep the array empty while sizing the envelope, including the exact
	// escaped nextAfter. Each encoded message contributes one newline, so
	// all but the last newline count as the commas between array elements.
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
