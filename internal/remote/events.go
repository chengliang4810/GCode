package remote

import (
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
	writeFrame := func(write func() error) bool {
		return writeAndFlushStream(controller, 15*time.Second, func() error {
			if err := write(); err != nil {
				return err
			}
			if compressed != nil {
				return compressed.Flush()
			}
			return nil
		}) == nil
	}
	var encoder wire.Encoder
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-revoked:
			return
		case <-heartbeat.C:
			if !writeFrame(func() error {
				_, err := io.WriteString(frames, ": heartbeat\n\n")
				return err
			}) {
				return
			}
		case event, ok := <-stream:
			if !ok || streamRevoked(revoked) {
				return
			}
			if event.Snapshot != nil {
				snapshot := *event.Snapshot
				remoteSnapshot(&snapshot)
				s.terminalProjection(r, &snapshot)
				event.Snapshot = &snapshot
			} else if update, ok := event.Update.(*contracts.Sections); ok && update.State.Runtime != nil {
				remote := *update
				remoteSnapshot(&remote.State)
				event.Update = &remote
			}
			frame, err := encoder.Encode(event)
			if err != nil {
				return
			}
			s.terminalEvent(r, &frame)
			data, err := json.Marshal(frame)
			if err != nil {
				return
			}
			if !writeFrame(func() error {
				_, err := fmt.Fprintf(frames, "id: %s:%d\ndata: %s\n\n", streamID, event.Sequence, data)
				return err
			}) {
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
			if !writeFrame(func() error {
				_, err := fmt.Fprintf(frames, "data: %s\n\n", data)
				return err
			}) {
				return
			}
		}
	}
}
