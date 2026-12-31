package remote

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/projection"
	"gcode/internal/remote/wire"
)

const snapshotTagHeader = "X-GCode-Snapshot-Tag"

// A matching cursor lets us check the content before writing. In the common
// cold case hash the same sections as they are sent, without a second pass.
func (w *projectionWriter) snapshot(r *http.Request, epoch, offer string, event contracts.Event, cached map[string]bool) (string, bool, error) {
	if offer == "" || event.Kind != contracts.EventSnapshot {
		return "", false, w.sections(event.Snapshot, event.Replaces, cached)
	}
	check := len(offer) == sha256.Size*2 && r.Header.Get("Last-Event-ID") == fmt.Sprintf("%s:%d", epoch, event.Sequence)
	h := sha256.New()
	device := requestDevice(r)
	enc := json.NewEncoder(h)
	if err := enc.Encode([]string{epoch, device.ID, string(device.Scope), r.URL.RawQuery}); err != nil {
		return "", false, err
	}
	snapshot := *event.Snapshot
	parts := w
	if check {
		parts = &projectionWriter{}
	}
	parts.observe = func(key projectionKey, data []byte) error {
		if err := enc.Encode(key); err != nil {
			return err
		}
		fmt.Fprintf(h, "%d:", len(data))
		h.Write(data)
		return r.Context().Err()
	}
	if err := parts.sections(&snapshot, event.Replaces, cached); err != nil {
		return "", false, err
	}
	parts.observe = nil
	original := event.Snapshot
	event.Snapshot = &snapshot
	if err := enc.Encode(event); err != nil {
		return "", false, err
	}
	tag := hex.EncodeToString(h.Sum(nil))
	if check && tag != offer {
		return tag, false, w.sections(original, event.Replaces, cached)
	}
	// Seed the wire encoder with the same metadata even on a cache hit.
	*original = snapshot
	return tag, check, nil
}

const deviceScopeHeader = "X-GCode-Device-Scope"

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
		var receiptFrames <-chan contracts.Event
		if r.URL.Path != "/v1/alerts" {
			frames, stop := receipts.subscribe(sessionIDs)
			defer stop()
			receiptFrames = frames
		}
		device := requestDevice(r)
		w.Header().Set(deviceScopeHeader, string(device.Scope))
		s.Devices.trackStream(device.ID, 1)
		defer s.Devices.trackStream(device.ID, -1)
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
	var alerts alertProjection
	var encoder wire.Encoder
	var versions map[string]bool
	cached := advertisedFiles(r)
	offer := r.Header.Get(snapshotTagHeader)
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
			if r.URL.Path == "/v1/alerts" {
				if data := alerts.update(event); data != nil {
					if writeFrame(func() error { _, err := fmt.Fprintf(frames, "data: %s\n\n", data); return err }) != nil {
						return
					}
				}
				continue
			}
			if event.Message != nil {
				event.Message = remoteBrowserMessage(event.Message)
			}
			var tag string
			var reuse bool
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
				event.Snapshot = &snapshot
				var err error
				tag, reuse, err = parts.snapshot(r, streamID, offer, event, cached)
				if err != nil {
					return
				}
				if offer != "" {
					offer = "want"
				}
				cached = nil
			} else if update, ok := event.Update.(*projection.Sections); ok {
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
			frame.SnapshotTag = tag
			if reuse {
				frame.Snapshot = nil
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
		b.tag = frame.SnapshotTag
		if b.tag != "" && (len(b.tag) != sha256.Size*2 || frame.Kind != contracts.EventSnapshot || frame.Patch != nil ||
			cursor != fmt.Sprintf("%s:%d", b.epoch, frame.Sequence) || b.epoch == "" ||
			frame.Snapshot == nil && (parts.number != 0 || b.tag != b.offered.tag || cursor != b.offered.id)) {
			return contracts.Event{}, "", errInvalidProjection
		}
		event, err := parts.bodies.event(frame, b.cached)
		if event.Snapshot != nil || b.tag != "" {
			b.offered = eventCursor{}
			b.cached = nil
		}
		return event, cursor, err
	}
	if err := scanner.Err(); err != nil {
		return contracts.Event{}, "", err
	}
	return contracts.Event{}, "", io.EOF
}
