package remote

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gcode/internal/storage"
)

// A full checkpoint is under 19 KiB. One atomic replacement covers both
// admission and eviction, without an append log, compaction or a second index.
// Rows: key hash, command hash, Unix nanoseconds, outcome. No user text.
const (
	ledgerName    = "command-receipts.bin"
	ledgerMagic   = "GCR1"
	ledgerRowSize = sha256.Size*2 + 8 + 1
	ledgerMaxSize = len(ledgerMagic) + idempotencyEntries*ledgerRowSize + sha256.Size
)

const (
	claimPending byte = iota
	claimAccepted
	claimRejected
	claimStaleSettings
	claimStaleProvider
	claimQuestionClosed
	claimRunChanged
	claimQueueChanged
)

func (d *Devices) commandLedger(now func() time.Time) (*idempotencyLedger, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ledger != nil {
		return d.ledger, nil
	}
	if now == nil {
		now = time.Now
	}
	l := &idempotencyLedger{dir: filepath.Dir(d.path), now: now}
	if err := l.load(); err != nil {
		return nil, fmt.Errorf("open remote command ledger: %w", err)
	}
	d.ledger = l
	return l, nil
}

func (l *idempotencyLedger) load() error {
	f, err := os.Open(filepath.Join(l.dir, ledgerName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(ledgerMaxSize)+1))
	if err != nil {
		return err
	}
	end := len(data) - sha256.Size
	invalid := errors.New("invalid command checkpoint; refusing to forget prior submissions")
	if end < len(ledgerMagic) || len(data) > ledgerMaxSize || !bytes.HasPrefix(data, []byte(ledgerMagic)) {
		return invalid
	}
	sum := sha256.Sum256(data[:end])
	rows := data[len(ledgerMagic):end]
	if !bytes.Equal(sum[:], data[end:]) || len(rows)%ledgerRowSize != 0 {
		return invalid
	}
	for len(rows) > 0 {
		entry := &idempotencyEntry{
			key: [32]byte(rows[:32]), digest: [32]byte(rows[32:64]),
			at: time.Unix(0, int64(binary.LittleEndian.Uint64(rows[64:72]))),
		}
		entry.outcome.status = rows[72]
		switch entry.outcome.status {
		case claimPending:
			entry.outcome.err = unknownOutcomeCode
		case claimAccepted:
		case claimRejected:
			entry.outcome.err = "command-previously-rejected"
		case claimStaleSettings:
			entry.outcome.err = staleRevisionCode
		case claimStaleProvider:
			entry.outcome.err = staleProviderCode
		case claimQuestionClosed:
			entry.outcome.err = questionClosedCode
		case claimRunChanged:
			entry.outcome.err = runChangedCode
		case claimQueueChanged:
			entry.outcome.err = queueChangedCode
		default:
			return invalid
		}
		l.entries = append(l.entries, entry)
		rows = rows[ledgerRowSize:]
	}
	return nil
}

func (l *idempotencyLedger) save(entries []*idempotencyEntry) error {
	// Admission and completion are serialized and overwrite every byte.
	if l.buffer == nil {
		l.buffer = make([]byte, ledgerMaxSize)
	}
	data := l.buffer[:len(ledgerMagic)+len(entries)*ledgerRowSize+sha256.Size]
	copy(data, ledgerMagic)
	row := data[len(ledgerMagic):]
	for _, entry := range entries {
		copy(row[:32], entry.key[:])
		copy(row[32:64], entry.digest[:])
		binary.LittleEndian.PutUint64(row[64:72], uint64(entry.at.UnixNano()))
		row[72] = entry.outcome.status
		row = row[ledgerRowSize:]
	}
	sum := sha256.Sum256(data[:len(data)-sha256.Size])
	copy(row, sum[:])
	root, err := os.OpenRoot(l.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return storage.WriteBytesRoot(root, ledgerName, data)
}
