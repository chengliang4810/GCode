package remote

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
)

func (s Server) eventHandler(streamID string, receipts *receiptHub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		revoked, active := s.deviceRevocation(r)
		if !active {
			Unauthorized(w)
			return
		}
		sessionIDs, err := sessionScopeFromRequest(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var after uint64
		resuming := false
		if epoch, cursor, found := strings.Cut(r.Header.Get("Last-Event-ID"), ":"); found && epoch == streamID {
			resuming = true
			after, err = strconv.ParseUint(cursor, 10, 64)
			if err != nil {
				http.Error(w, "invalid event cursor", http.StatusBadRequest)
				return
			}
		}
		var stream <-chan contracts.Event
		if resume, ok := s.Core.(contracts.EventResumeService); ok && resuming {
			stream, err = resume.SubscribeFrom(r.Context(), after, sessionIDs...)
		} else {
			stream, err = s.Core.Subscribe(r.Context(), sessionIDs...)
		}
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		receiptFrames, stopReceipts := receipts.subscribe(sessionIDs)
		defer stopReceipts()
		s.writeEvents(w, r, streamID, revoked, stream, receiptFrames)
	}
}

func (s Server) writeEvents(w http.ResponseWriter, r *http.Request, streamID string, revoked <-chan struct{}, stream, receiptFrames <-chan contracts.Event) {
	w.Header().Set(streamEpochHeader, streamID)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	controller := http.NewResponseController(w)
	var frames io.Writer = w
	var compressed *gzip.Writer
	if acceptsGzip(r.Header.Get("Accept-Encoding")) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		compressed = gzip.NewWriter(w)
		defer compressed.Close()
		frames = compressed
	}
	writeFrame := func(write func() error) error {
		return writeAndFlushStream(controller, 15*time.Second, func() error {
			if err := write(); err != nil {
				return err
			}
			if compressed != nil {
				return compressed.Flush()
			}
			return nil
		})
	}
	var encoder wire.Encoder
	var versions map[string]bool
	cached := advertisedFiles(r)
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-revoked:
			return
		case <-heartbeat.C:
			if writeFrame(func() error {
				_, err := io.WriteString(frames, ": heartbeat\n\n")
				return err
			}) != nil {
				return
			}
		case event, ok := <-stream:
			if !ok || streamRevoked(revoked) {
				return
			}
			if event.Message != nil {
				event.Message = remoteBrowserMessage(event.Message)
			}
			var parts projectionWriter
			parts.write = func(line []byte, final bool) error {
				if r.Context().Err() != nil || streamRevoked(revoked) {
					return io.ErrClosedPipe
				}
				return writeFrame(func() error {
					if parts.number > 0 {
						if _, err := io.WriteString(frames, "event: projection\n"); err != nil {
							return err
						}
					}
					if final {
						if _, err := fmt.Fprintf(frames, "id: %s:%d\n", streamID, event.Sequence); err != nil {
							return err
						}
					}
					_, err := fmt.Fprintf(frames, "data: %s\n\n", line)
					return err
				})
			}
			if event.Snapshot != nil {
				snapshot := *event.Snapshot
				remoteSnapshot(r, &snapshot)
				s.terminalProjection(r, &snapshot)
				versions = fileVersions(snapshot.Files)
				if parts.sections(&snapshot, event.Replaces, cached) != nil {
					return
				}
				cached = nil
				event.Snapshot = &snapshot
			} else if update, ok := event.Update.(*contracts.Sections); ok {
				remote := *update
				remoteSnapshot(r, &remote.State)
				if parts.sections(&remote.State, update.Replaces, versions) != nil {
					return
				}
				if update.Replaces(contracts.DomainFiles) {
					versions = fileVersions(update.State.Files)
				}
				event.Update = &remote
			} else if event.Message != nil {
				if changes := messageChanges(event.Message); largeChanges(changes) {
					if parts.changes(changes) != nil {
						return
					}
					event.Message = withMessageChanges(event.Message, changes)
				}
			}
			frame, err := encoder.Encode(event)
			if err != nil {
				return
			}
			s.terminalEvent(r, &frame)
			if err := parts.finish(frame); err != nil {
				return
			}
			// Receipts must never advance the state cursor used for replay.
		case receipt, ok := <-receiptFrames:
			if !ok || streamRevoked(revoked) {
				return
			}
			data, err := json.Marshal(receipt)
			if err != nil {
				return
			}
			if writeFrame(func() error {
				_, err := fmt.Fprintf(frames, "data: %s\n\n", data)
				return err
			}) != nil {
				return
			}
		}
	}
}

func (b *clientEventStream) readEvent(scanner *bufio.Scanner) (contracts.Event, string, error) {
	var cursor string
	var parts projectionReader
	var segmented bool
	for scanner.Scan() {
		line := scanner.Bytes()
		if bytes.Equal(line, []byte("event: projection")) {
			segmented = true
			continue
		}
		if id, ok := bytes.CutPrefix(line, []byte("id: ")); ok {
			cursor = string(id)
			continue
		}
		data, ok := bytes.CutPrefix(line, []byte("data: "))
		if !ok {
			continue
		}
		if segmented {
			segmented = false
			var err error
			data, err = parts.accept(data)
			if err != nil || (data != nil) != (cursor != "") {
				return contracts.Event{}, "", errInvalidProjection
			}
			if data == nil {
				continue
			}
		} else if parts.number != 0 {
			return contracts.Event{}, "", errInvalidProjection
		}
		var frame wire.Frame
		if err := json.Unmarshal(data, &frame); err != nil {
			return contracts.Event{}, "", err
		}
		event, err := parts.bodies.event(frame, b.cached)
		if event.Snapshot != nil {
			b.cached = nil
		}
		return event, cursor, err
	}
	if err := scanner.Err(); err != nil {
		return contracts.Event{}, "", err
	}
	return contracts.Event{}, "", io.EOF
}
