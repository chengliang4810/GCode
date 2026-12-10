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
	build := func(keep int) ShellSnapshot {
		messages := make(map[string][]Message, len(snapshot.Messages))
		for id, list := range snapshot.Messages {
			if keep <= 0 {
				// No tails at all is a legal (if useless) shell: the bodies are
				// then paged in full, so the map stays empty instead of carrying
				// empty lists that look like an empty transcript.
				break
			}
			if keep < len(list) {
				list = list[len(list)-keep:]
			}
			messages[id] = list
		}
		return ShellSnapshot{
			SchemaVersion: snapshot.SchemaVersion,
			Revision:      snapshot.Revision,
			Sequence:      sequence,
			Sessions:      snapshot.Sessions,
			SessionGroups: snapshot.SessionGroups,
			Messages:      messages,
			Tail:          keep,
			TailTruncated: keep < tail,
			Lazy:          lazy,
		}
	}
	// The encoded size only grows with the number of kept messages (each step
	// adds messages that were not in the smaller answer), so a binary search for
	// the largest tail that fits is exact and costs a handful of encodings.
	keep, fits, err := shellTailThatFits(build, 0, tail)
	if err != nil {
		return ShellSnapshot{}, err
	}
	if !fits {
		return ShellSnapshot{}, ErrShellOverBudget
	}
	return build(keep), nil
}

// shellTailThatFits finds the largest tail count whose encoded shell is within
// ShellSnapshotBytes. The first answer proves the floor; without tails nothing
// can be trimmed any more, so a floor over budget is reported as "does not fit".
func shellTailThatFits(build func(int) ShellSnapshot, low, high int) (int, bool, error) {
	size, err := build(low).Bytes()
	if err != nil {
		return 0, false, err
	}
	if size > ShellSnapshotBytes {
		return 0, false, nil
	}
	for low < high {
		middle := (low + high + 1) / 2
		size, err := build(middle).Bytes()
		if err != nil {
			return 0, false, err
		}
		if size <= ShellSnapshotBytes {
			low = middle
			continue
		}
		high = middle - 1
	}
	return low, true, nil
}

// Bytes reports the encoded size of the shell, which is the number the shell
// budget measures before compression happens.
func (s ShellSnapshot) Bytes() (int, error) {
	encoded, err := json.Marshal(s)
	if err != nil {
		return 0, err
	}
	return len(encoded), nil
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
		index := slices.IndexFunc(messages, func(message Message) bool { return message.ID == after })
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
	// The envelope is measured once with an empty page; every message then adds
	// its own encoding plus one separator, which is how encoding/json lays out an
	// array of objects. pageReserveBytes covers the two fields whose values are
	// only known after the walk (nextAfter and hasMore).
	envelope, err := json.Marshal(page)
	if err != nil {
		return MessagePage{}, err
	}
	size := len(envelope) + pageReserveBytes
	for index := start; index < len(messages); index++ {
		if len(page.Messages) >= limit {
			break
		}
		body, err := json.Marshal(messages[index])
		if err != nil {
			return MessagePage{}, err
		}
		added := len(body)
		if len(page.Messages) > 0 {
			added++ // the comma between array elements
		}
		if size+added > MessagePageBytes && len(page.Messages) > 0 {
			break
		}
		size += added
		page.Messages = append(page.Messages, messages[index])
	}
	if len(page.Messages) > 0 {
		page.NextAfter = page.Messages[len(page.Messages)-1].ID
	}
	page.HasMore = start+len(page.Messages) < len(messages)
	// The byte walk above is an estimate for nextAfter and hasMore. The final
	// encoding is measured exactly and trimmed until it fits, so a page never
	// leaves the budget it promises, and it still carries at least one message.
	// writeJSON uses json.Encoder.Encode, whose trailing newline is part of the
	// protocol response body and therefore part of the budget.
	for len(page.Messages) > 1 {
		encoded, err := json.Marshal(page)
		if err != nil {
			return MessagePage{}, err
		}
		if len(encoded)+pageJSONEncoderSuffixBytes <= MessagePageBytes {
			break
		}
		page.Messages = page.Messages[:len(page.Messages)-1]
		page.NextAfter = page.Messages[len(page.Messages)-1].ID
		page.HasMore = true
	}
	return page, nil
}

// pageReserveBytes is the slack reserved for the fields a page only fills in
// after its messages are chosen: `"hasMore":true` and
// `"nextAfter":"<id>"`.
const pageReserveBytes = 64

// json.Encoder.Encode appends one newline after the JSON value. The remote
// writeJSON helper uses that encoder, so the response budget must include it.
const pageJSONEncoderSuffixBytes = 1
