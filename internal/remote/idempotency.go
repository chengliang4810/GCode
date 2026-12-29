package remote

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/remote/wire"
)

// The idempotency budget. The numbers mirror docs/remote-protocol-gates.json
// (budgets.idempotencyEntries and budgets.idempotencySeconds); the gate test
// reads that same file, so a drift between the two fails instead of shipping.
const (
	idempotencyEntries = 256
	idempotencyTTL     = 24 * time.Hour
	staleRevisionCode  = "stale-revision"
	staleProviderCode  = "stale-provider"
	questionClosedCode = "question-closed"
	runChangedCode     = "run-changed"
	queueChangedCode   = "queue-changed"
	unknownOutcomeCode = "command-outcome-unknown"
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
	// errCommandLedgerFull means every retained row is running or unconfirmed.
	// Refusing a new id keeps the bounded ledger bounded instead of evicting an
	// in-flight row and allowing its side effect to run twice.
	errCommandLedgerFull = errors.New("command-ledger-full")
	// A precondition on an unsupported domain must never be silently ignored.
	errExpectedRevisionUnsupported = errors.New("expected-revision-unsupported")
)

// Error details are for live clients only. A reopened host retains the outcome
// class but must not persist service errors containing secrets or input text.
type idempotencyOutcome struct {
	status byte
	err    string
}

type idempotencyEntry struct {
	key, digest [sha256.Size]byte
	at          time.Time
	done        chan struct{} // non-nil only while the original request runs
	outcome     idempotencyOutcome
}

// Insertion order is also the on-disk order. At most 256 small entries are
// scanned; there is no second index or replay-driven refresh of the window.
type idempotencyLedger struct {
	mu      sync.Mutex
	now     func() time.Time
	dir     string
	entries []*idempotencyEntry
	buffer  []byte // used only by save under mu
}

func (l *idempotencyLedger) begin(ctx context.Context, id string, digest [32]byte) (bool, idempotencyOutcome, error) {
	if id == "" {
		return false, idempotencyOutcome{}, errCommandIDRequired
	}
	key := sha256.Sum256([]byte(id))
	l.mu.Lock()
	now := l.now()
	l.entries = slices.DeleteFunc(l.entries, func(entry *idempotencyEntry) bool {
		return entry.done == nil && now.Sub(entry.at) >= idempotencyTTL
	})
	for _, entry := range l.entries {
		if entry.key != key {
			continue
		}
		done := entry.done
		l.mu.Unlock()
		if entry.digest != digest {
			return false, idempotencyOutcome{}, errCommandIDConflict
		}
		if done != nil {
			select {
			case <-done:
			case <-ctx.Done():
				return false, idempotencyOutcome{}, ctx.Err()
			}
		}
		return false, entry.outcome, nil
	}
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, idempotencyOutcome{}, err
	}
	next := l.entries
	if len(next) == idempotencyEntries {
		victim := slices.IndexFunc(next, func(entry *idempotencyEntry) bool {
			return entry.done == nil && entry.outcome.status != claimPending
		})
		if victim < 0 {
			return false, idempotencyOutcome{}, errCommandLedgerFull
		}
		next = slices.Delete(slices.Clone(next), victim, victim+1)
	}
	next = append(next, &idempotencyEntry{key: key, digest: digest, at: now, done: make(chan struct{})})
	if err := l.save(next); err != nil {
		return false, idempotencyOutcome{}, err
	}
	l.entries = next
	return true, idempotencyOutcome{}, nil
}

// The receipt must be durable before notifying either HTTP or event subscribers.
// A lost commit leaves the pre-execution claim, never permission to run again.
func (l *idempotencyLedger) finish(id string, result idempotencyOutcome) idempotencyOutcome {
	key := sha256.Sum256([]byte(id))
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, entry := range l.entries {
		if entry.key != key || entry.done == nil {
			continue
		}
		done := entry.done
		entry.done, entry.outcome = nil, result
		if err := l.save(l.entries); err != nil {
			entry.outcome = idempotencyOutcome{status: claimPending, err: unknownOutcomeCode}
		}
		close(done)
		return entry.outcome
	}
	return idempotencyOutcome{status: claimPending, err: unknownOutcomeCode}
}

// commandDigest is the stable fingerprint of one command body. json.Marshal sorts
// map keys, so the same command decoded from JSON always digests the same way;
// a client reusing a commandId for a different command produces a different
// digest and is refused with 409.
func commandDigest(command contracts.Operation) ([32]byte, error) {
	data, err := encodeOperation(command)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(data), nil
}

// commandReply is the answer of POST /v1/commands. 202 means "accepted and
// executed", 200 means "this id replayed the first result" and 4xx means the
// command was refused (the same body shape carries the cause).
type commandReply struct {
	CommandID string            `json:"commandId"`
	OK        bool              `json:"ok"`
	Error     string            `json:"error,omitempty"`
	Replayed  bool              `json:"replayed,omitempty"`
	Patch     *wire.DomainPatch `json:"patch,omitempty"`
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
		var submission submissionEnvelope
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCommandBytes))
		decoder.DisallowUnknownFields()
		invalid := func() { writeJSONStatus(w, http.StatusBadRequest, commandRejection{Error: "invalid-command"}) }
		if err := decoder.Decode(&submission); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
			invalid()
			return
		}
		var fields map[string]json.RawMessage
		var kind string
		if json.Unmarshal(submission.Command, &fields) != nil || json.Unmarshal(fields["kind"], &kind) != nil || kind == "" {
			invalid()
			return
		}
		route, known := operationRoutes[kind]
		if !known || !hostauth.Allows(requestDevice(r).Scope, route.scope) || isTerminalCommand(kind) && !s.terminalAllowed(r) {
			ScopeDenied(w)
			return
		}
		command, err := route.decode(fields)
		if err != nil {
			invalid()
			return
		}
		if update, ok := command.(contracts.UpdateSettings); ok {
			if submission.ExpectedRevision == 0 {
				writeJSONStatus(w, http.StatusBadRequest, commandRejection{Error: "expected-revision-required"})
				return
			}
			if update.Settings == nil {
				invalid()
				return
			}
			update.Settings.Revision = submission.ExpectedRevision
		} else if submission.ExpectedRevision != 0 {
			writeJSONStatus(w, http.StatusBadRequest, commandRejection{Error: errExpectedRevisionUnsupported.Error()})
			return
		}
		if save, ok := command.(contracts.SaveProvider); ok && save.Provider != nil {
			save.Provider.Remote = true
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
			if r.Context().Err() == nil {
				writeJSONStatus(w, http.StatusServiceUnavailable, commandRejection{Error: "command-ledger-unavailable"})
			}
			return
		}
		if !first {
			s.writeCommandReply(w, r, submission.CommandID, outcome, true)
			return
		}
		func() {
			// A panic also releases concurrent replays without erasing the claim.
			outcome = idempotencyOutcome{status: claimPending, err: unknownOutcomeCode}
			defer func() { outcome = ledger.finish(submission.CommandID, outcome) }()
			outcome = s.runCommand(r.Context(), command)
		}()
		s.publishReceipt(receipts, submission.CommandID, command, outcome)
		s.writeCommandReply(w, r, submission.CommandID, outcome, false)
	}
}

func (s Server) writeCommandReply(w http.ResponseWriter, r *http.Request, id string, outcome idempotencyOutcome, replay bool) {
	reply := commandReply{CommandID: id, OK: outcome.status == claimAccepted, Error: outcome.err, Replayed: replay}
	status := http.StatusAccepted
	if outcome.status == claimStaleSettings {
		// A replay still reports the original refusal, but offers a fresh
		// settings baseline. The ledger must not retain settings or secrets.
		status = http.StatusConflict
		if snapshot, err := s.Core.Snapshot(r.Context()); err == nil {
			remoteSnapshot(r, &snapshot)
			if value, ok := wire.DomainValue(snapshot, contracts.DomainSettings); ok {
				reply.Patch = &wire.DomainPatch{Domain: contracts.DomainSettings, Value: value}
			}
		}
	} else if outcome.status == claimStaleProvider || outcome.status == claimQuestionClosed || outcome.status == claimRunChanged || outcome.status == claimQueueChanged {
		status = http.StatusConflict
	} else if outcome.status == claimPending && !replay {
		writeJSONStatus(w, http.StatusServiceUnavailable, commandRejection{Error: unknownOutcomeCode})
		return
	} else if !reply.OK {
		status = http.StatusBadRequest
	}
	if replay {
		status = http.StatusOK
	}
	writeJSONStatus(w, status, reply)
}

// runCommand is the one place a remote submission reaches the core, so the
// desktop-only refusal cannot be forgotten on a new command kind.
func (s Server) runCommand(ctx context.Context, command contracts.Operation) idempotencyOutcome {
	if change, ok := command.(contracts.ChangeBackground); ok && change.Action == contracts.InstallBackground {
		return idempotencyOutcome{status: claimRejected, err: "background installation from a local path is desktop-only"}
	}
	if err := command.Apply(ctx, s.Core); err != nil {
		if errors.Is(err, contracts.ErrQueueChanged) {
			return idempotencyOutcome{status: claimQueueChanged, err: queueChangedCode}
		}
		if errors.Is(err, contracts.ErrRunChanged) {
			return idempotencyOutcome{status: claimRunChanged, err: runChangedCode}
		}
		if errors.Is(err, contracts.ErrQuestionClosed) {
			return idempotencyOutcome{status: claimQuestionClosed, err: questionClosedCode}
		}
		if errors.Is(err, contracts.ErrSettingsChanged) {
			return idempotencyOutcome{status: claimStaleSettings, err: staleRevisionCode}
		}
		if errors.Is(err, contracts.ErrProviderConfigurationChanged) {
			return idempotencyOutcome{status: claimStaleProvider, err: staleProviderCode}
		}
		return idempotencyOutcome{status: claimRejected, err: err.Error()}
	}
	return idempotencyOutcome{status: claimAccepted}
}
