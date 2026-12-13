package remote

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/contracts"
)

// The idempotency budget. The numbers mirror docs/remote-protocol-v2-gates.json
// (budgets.idempotencyEntries and budgets.idempotencySeconds); the gate test
// reads that same file, so a drift between the two fails instead of shipping.
const (
	idempotencyEntries = 256
	idempotencyTTL     = 600 * time.Second
	staleRevisionCode  = "stale-revision"
)

// The refusals the command plane answers itself, before the core sees
// anything. They are protocol causes, not error text, because a client has to
// branch on them (retry with an id / stop retrying a conflicting id).
var (
	// errCommandIDRequired means the submission carried no commandId.
	errCommandIDRequired = errors.New("command-id-required")
	// errCommandIDConflict means the same commandId was already used for a
	// different command body.
	errCommandIDConflict = errors.New("command-id-conflict")
	// errCommandLedgerFull means every retained ledger row is still running.
	// Refusing a new id keeps the bounded ledger bounded instead of evicting an
	// in-flight row and allowing its side effect to run twice.
	errCommandLedgerFull = errors.New("command-ledger-full")
	// A precondition on an unsupported domain must never be silently ignored.
	errExpectedRevisionUnsupported = errors.New("expected-revision-unsupported")
)

// idempotencyOutcome is one command's result and, on replay, the answer. It
// deliberately holds no command body: the ledger must not keep long text,
// attachments or credentials in memory for ten minutes (§4.3).
type idempotencyOutcome struct {
	ok            bool
	err           string
	staleSettings bool
}

// idempotencyEntry is one ledger row. done is closed once the first submission
// settles, which is how a concurrent replay waits for the first result instead
// of running the command a second time.
type idempotencyEntry struct {
	digest  [32]byte
	at      time.Time
	done    chan struct{}
	settled bool
	outcome idempotencyOutcome
}

// Store a fixed-size key for each opaque client ID. A long ID is valid on the
// wire, but the retention window should not keep its entire string alive.
type commandKey [sha256.Size]byte

// idempotencyLedger remembers the recent commandIds a client submitted, so the
// same id — a retry over a flaky network, a client that lost the response —
// executes once and answers with the first result.
//
// The bounded semantics below are part of the contract, not an implementation
// detail:
//
//   - The key is the client-generated commandId; the value is the first result
//     (recorded as the digest of the command body, the success bit and the
//     error text). No command body is stored.
//   - At most idempotencyEntries rows, evicted in insertion order (FIFO, not
//     LRU: a replay does not refresh a row, so retention is a plain 10-minute
//     window instead of "as long as somebody keeps retrying"). In-flight rows
//     are never evicted; if all rows are in flight, a new id is refused until a
//     slot is available.
//   - Each row expires idempotencyTTL after the first submission.
//   - After eviction or expiry, a replay of the same commandId is treated as a
//     new command and executes again. That is the deliberate trade-off of
//     bounded memory: the host promises deduplication only inside "the last 256
//     submissions of the last 10 minutes", keeps nothing on disk and never grows
//     without limit. A client that must avoid a second side effect has to read
//     the first result (the HTTP answer or the command.applied frame) inside
//     that window.
//   - The ledger lives in memory only: a host restart starts empty.
type idempotencyLedger struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[commandKey]*idempotencyEntry
	order   []commandKey // insertion order, front = oldest
}

// newIdempotencyLedger builds the ledger for one listener. now is the clock that
// decides expiry; nil means time.Now, and tests inject a controllable clock so
// the ten-minute window is exercised without sleeping.
func newIdempotencyLedger(now func() time.Time) *idempotencyLedger {
	if now == nil {
		now = time.Now
	}
	return &idempotencyLedger{now: now, entries: make(map[commandKey]*idempotencyEntry, idempotencyEntries)}
}

// begin claims one submission. first=true means this call is the one that must
// execute; the caller owns the row until it calls finish. first=false means the
// same id with the same body already ran: outcome is the first result and the
// caller must execute nothing.
//
// A concurrent replay of an id whose first submission is still running blocks
// until it settles, then reports the first result. The wait honours the caller's
// context, so a client that gave up does not keep a handler alive.
func (l *idempotencyLedger) begin(ctx context.Context, commandID string, digest [32]byte) (first bool, outcome idempotencyOutcome, err error) {
	if commandID == "" {
		return false, idempotencyOutcome{}, errCommandIDRequired
	}
	// The body digest is what separates a retry from a client reusing an id for
	// a different command; comparing bodies directly would keep megabytes alive
	// per row, so the digest stands in for it.
	key := sha256.Sum256([]byte(commandID))
	l.mu.Lock()
	now := l.now()
	// Look up the requested ID before reclaiming capacity. Only settled rows
	// past their deadline may re-enter the new-submission path below.
	if entry := l.entries[key]; entry != nil && (!entry.settled || now.Sub(entry.at) < idempotencyTTL) {
		if entry.digest != digest {
			l.mu.Unlock()
			return false, idempotencyOutcome{}, errCommandIDConflict
		}
		l.mu.Unlock()
		select {
		case <-entry.done:
			// finish writes the first outcome before closing done.
			return false, entry.outcome, nil
		case <-ctx.Done():
			return false, idempotencyOutcome{}, ctx.Err()
		}
	}
	l.pruneExpiredLocked(now)
	if len(l.entries) >= idempotencyEntries && !l.evictOldestSettledLocked() {
		l.mu.Unlock()
		return false, idempotencyOutcome{}, errCommandLedgerFull
	}
	l.entries[key] = &idempotencyEntry{digest: digest, at: now, done: make(chan struct{})}
	l.order = append(l.order, key)
	l.mu.Unlock()
	return true, idempotencyOutcome{}, nil
}

// finish records the first result and releases every replay waiting on it. It
// must be called for every begin that returned first=true, including the paths
// that refuse the command: a row left open would make the next replay of that
// id wait for a result that never comes.
func (l *idempotencyLedger) finish(commandID string, outcome idempotencyOutcome) {
	key := sha256.Sum256([]byte(commandID))
	l.mu.Lock()
	entry, ok := l.entries[key]
	if ok && entry.settled {
		// Already settled by an earlier finish; closing twice would panic.
		l.mu.Unlock()
		return
	}
	if ok {
		entry.outcome = outcome
		entry.settled = true
	}
	l.mu.Unlock()
	if ok {
		close(entry.done)
	}
}

// pruneExpiredLocked removes only settled rows whose retention window ended.
// It runs only for a genuinely new command; a normal replay never scans the
// insertion order and cannot evict its own row.
func (l *idempotencyLedger) pruneExpiredLocked(now time.Time) {
	l.order = slices.DeleteFunc(l.order, func(id commandKey) bool {
		entry, ok := l.entries[id]
		if !ok {
			return true
		}
		if !entry.settled || now.Sub(entry.at) < idempotencyTTL {
			return false
		}
		delete(l.entries, id)
		return true
	})
}

// evictOldestSettledLocked frees one slot for a new command. In-flight rows are
// never evicted: doing so would permit the same command to execute twice.
func (l *idempotencyLedger) evictOldestSettledLocked() bool {
	for index, id := range l.order {
		entry, ok := l.entries[id]
		if !ok || !entry.settled {
			continue
		}
		delete(l.entries, id)
		l.order = slices.Delete(l.order, index, index+1)
		return true
	}
	return false
}

// commandDigest is the stable fingerprint of one command body. json.Marshal sorts
// map keys, so the same command decoded from JSON always digests the same way;
// a client reusing a commandId for a different command produces a different
// digest and is refused with 409.
func commandDigest(command contracts.Command) ([32]byte, error) {
	data, err := json.Marshal(command)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(data), nil
}

// commandReply is the answer of POST /v1/commands. 202 means "accepted and
// executed", 200 means "this id replayed the first result" and 4xx means the
// command was refused (the same body shape carries the cause).
type commandReply struct {
	CommandID string                 `json:"commandId"`
	OK        bool                   `json:"ok"`
	Error     string                 `json:"error,omitempty"`
	Replayed  bool                   `json:"replayed,omitempty"`
	Patch     *contracts.DomainPatch `json:"patch,omitempty"`
}

// commandRejection is the body of a refusal the command plane decides itself.
type commandRejection struct {
	Error string `json:"error"`
}

// commandHandler serves POST /v1/commands. It is the one mutating entry point, so
// the ledger, the receipt frame and the control scope all meet here.
//
// The order is part of the protocol: a missing id is refused before anything
// runs, a conflicting id is refused before anything runs, a replayed id answers
// the first result and runs nothing, and only a genuinely new id reaches the
// core.
func (s Server) commandHandler(ledger *idempotencyLedger, receipts *receiptHub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var submission contracts.CommandSubmission
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCommandBytes))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&submission); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
			writeJSONStatus(w, http.StatusBadRequest, commandRejection{Error: "invalid-command"})
			return
		}
		command := submission.Command
		if !Allows(requestDeviceScope(r), commandScope(command.Kind)) || isTerminalCommand(command.Kind) && !s.terminalAllowed(r) {
			ScopeDenied(w)
			return
		}
		if command.Kind == "settings.update" {
			if submission.ExpectedRevision == 0 {
				writeJSONStatus(w, http.StatusBadRequest, commandRejection{Error: "expected-revision-required"})
				return
			}
			if command.Settings == nil {
				writeJSONStatus(w, http.StatusBadRequest, commandRejection{Error: "invalid-command"})
				return
			}
			// Carry the precondition with the draft into the core's transaction.
			// Its value is also part of the command digest below.
			command.Settings.Revision = submission.ExpectedRevision
		} else if submission.ExpectedRevision != 0 {
			writeJSONStatus(w, http.StatusBadRequest, commandRejection{Error: errExpectedRevisionUnsupported.Error()})
			return
		}
		if strings.HasPrefix(command.Kind, "provider.") && command.Provider != nil {
			command.Provider.Remote = true
		}
		digest, err := commandDigest(command)
		if err != nil {
			writeJSONStatus(w, http.StatusBadRequest, commandRejection{Error: "invalid-command"})
			return
		}
		first, outcome, err := ledger.begin(r.Context(), submission.CommandID, digest)
		switch {
		case errors.Is(err, errCommandIDRequired):
			writeJSONStatus(w, http.StatusBadRequest, commandRejection{Error: errCommandIDRequired.Error()})
			return
		case errors.Is(err, errCommandIDConflict):
			writeJSONStatus(w, http.StatusConflict, commandRejection{Error: errCommandIDConflict.Error()})
			return
		case errors.Is(err, errCommandLedgerFull):
			w.Header().Set("Retry-After", "1")
			writeJSONStatus(w, http.StatusTooManyRequests, commandRejection{Error: errCommandLedgerFull.Error()})
			return
		case err != nil:
			// The caller left while waiting for the first submission of this id.
			// Nobody is left to answer, and the ledger row stays with its owner.
			return
		}
		if !first {
			s.writeCommandReply(w, r, submission.CommandID, outcome, true)
			return
		}
		// Every exit below settles the row, including a refusal or a panicking
		// core: an unsettled row would make the next replay of this id wait for a
		// result that never arrives.
		outcome = idempotencyOutcome{err: "command did not complete"}
		defer func() { ledger.finish(submission.CommandID, outcome) }()
		outcome = s.runCommand(r.Context(), command)
		s.publishReceipt(receipts, submission.CommandID, command, outcome)
		s.writeCommandReply(w, r, submission.CommandID, outcome, false)
	}
}

func (s Server) writeCommandReply(w http.ResponseWriter, r *http.Request, id string, outcome idempotencyOutcome, replay bool) {
	reply := commandReply{CommandID: id, OK: outcome.ok, Error: outcome.err, Replayed: replay}
	status := http.StatusAccepted
	if outcome.staleSettings {
		// A replay still reports the original refusal, but offers a fresh
		// settings baseline. The ledger must not retain settings or secrets.
		status = http.StatusConflict
		if snapshot, err := s.Core.Snapshot(r.Context()); err == nil {
			remoteSnapshot(&snapshot)
			if value, ok := contracts.DomainValue(snapshot, contracts.DomainSettings); ok {
				reply.Patch = &contracts.DomainPatch{Domain: contracts.DomainSettings, Value: value}
			}
		}
	} else if !outcome.ok {
		status = http.StatusBadRequest
	}
	if replay {
		status = http.StatusOK
	}
	writeJSONStatus(w, status, reply)
}

// runCommand is the one place a remote submission reaches the core, so the
// desktop-only refusal cannot be forgotten on a new command kind.
func (s Server) runCommand(ctx context.Context, command contracts.Command) idempotencyOutcome {
	if command.Kind == "background.install" {
		return idempotencyOutcome{err: "background installation from a local path is desktop-only"}
	}
	if err := s.Core.Execute(ctx, command); err != nil {
		if errors.Is(err, contracts.ErrSettingsChanged) {
			return idempotencyOutcome{err: staleRevisionCode, staleSettings: true}
		}
		return idempotencyOutcome{err: err.Error()}
	}
	return idempotencyOutcome{ok: true}
}
