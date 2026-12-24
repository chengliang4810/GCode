package host

import (
	"context"
	"io"

	"gcode/internal/contracts"
)

type toolOutputWriter struct {
	io.WriteCloser
	core      *Host
	ctx       context.Context
	sessionID string
}

func (e *Host) openToolOutput(ctx context.Context, session contracts.Session) (io.WriteCloser, string, error) {
	writer := &toolOutputWriter{core: e, ctx: ctx, sessionID: session.ID}
	var path string
	err := writer.save(func() error {
		var err error
		writer.WriteCloser, path, err = e.journal.OpenOutput(session)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return writer, path, nil
}

func (w *toolOutputWriter) Write(p []byte) (int, error) {
	n := 0
	err := w.save(func() error {
		written, err := w.WriteCloser.Write(p[n:])
		n += written
		return err
	})
	return n, err
}

func (w *toolOutputWriter) save(write func() error) error {
	err := write()
	if !retryableStorageError(err) {
		return err
	}
	e := w.core
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.waitForStorageLocked(w.sessionID, w.ctx.Done(), err, func() error {
		return e.withStateUnlocked(true, write)
	})
}
