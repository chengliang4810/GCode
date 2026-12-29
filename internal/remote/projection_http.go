package remote

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
)

const fileVersionsHeader = "X-GCode-File-Versions"

// A cold snapshot can take many active reads. Keep the network idle limit
// independent of the total size, just as for subscriptions.
func (c *Client) openProjection(ctx context.Context, path string) (*http.Response, []contracts.File, error) {
	ctx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(eventReadTimeout, cancel)
	response, cached, err := c.requestProjection(ctx, path, eventCursor{})
	timer.Stop()
	if err != nil {
		cancel()
		return nil, nil, err
	}
	response.Body = eventReadBody{ReadCloser: response.Body, cancel: cancel, idle: eventReadTimeout}
	return response, cached, nil
}

// Pin the advertised strings for this read. Another stream may replace the
// mirror before the reply arrives. Unadvertised files travel in full.
func (c *Client) requestProjection(ctx context.Context, path string, cursor eventCursor) (*http.Response, []contracts.File, error) {
	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, nil, err
	}
	if cursor.id != "" {
		req.Header.Set("Last-Event-ID", cursor.id)
	}
	if req.URL.Path == "/v1/events" {
		tag := cursor.tag
		if tag == "" {
			tag = "want"
		}
		req.Header.Set(snapshotTagHeader, tag)
	}
	var cached []contracts.File
	if req.URL.Path != "/v1/events" && req.URL.Path != "/v1/snapshot" && req.URL.Path != "/v1/state/files" {
		resp, err := c.send(req)
		return resp, nil, err
	}
	var keys strings.Builder
	c.localMu.Lock()
	for _, f := range c.local.Files {
		if f.Content == "" {
			continue
		}
		key := fileKey(f)
		if keys.Len()+len(key)+1 > 8192 {
			break
		}
		if keys.Len() > 0 {
			keys.WriteByte(',')
		}
		keys.WriteString(key)
		cached = append(cached, f)
	}
	c.localMu.Unlock()
	if len(cached) > 0 {
		req.Header.Set(fileVersionsHeader, keys.String())
	}
	resp, err := c.send(req)
	return resp, cached, err
}

func advertisedFiles(r *http.Request) map[string]bool {
	keys := make(map[string]bool)
	for key := range strings.SplitSeq(r.Header.Get(fileVersionsHeader), ",") {
		if key != "" {
			keys[key] = true
		}
	}
	return keys
}

func (s Server) writeProjection(w http.ResponseWriter, r *http.Request, snapshot contracts.Snapshot, domain contracts.Domain, sequence uint64) {
	w.Header().Set("Cache-Control", "no-store")
	revoked, active := s.deviceRevocation(r)
	if !active {
		Unauthorized(w)
		return
	}
	var parts projectionWriter
	var out io.Writer = w
	var compressed *gzip.Writer
	parts.write = func(line []byte, _ bool) error {
		if r.Context().Err() != nil || streamRevoked(revoked) {
			return io.ErrClosedPipe
		}
		if parts.number == 0 {
			w.Header().Set("Content-Type", "application/json")
		} else if parts.number == 1 {
			w.Header().Set("Content-Type", projectionType)
			w.Header().Add("Vary", "Accept-Encoding")
			if acceptsGzip(r.Header.Get("Accept-Encoding")) {
				w.Header().Set("Content-Encoding", "gzip")
				compressed = gzip.NewWriter(w)
				out = compressed
			}
		}
		_, err := out.Write(append(line, '\n'))
		return err
	}
	defer func() {
		if compressed != nil {
			_ = compressed.Close()
		}
	}()
	includes := func(d contracts.Domain) bool { return domain == "" || d == domain }
	if err := parts.sections(&snapshot, includes, advertisedFiles(r)); err != nil {
		return
	}
	var reply any = snapshot
	if domain != "" {
		value, ok := wire.DomainValue(snapshot, domain)
		if !ok {
			http.Error(w, "state domain cannot be encoded", http.StatusInternalServerError)
			return
		}
		reply = wire.DomainValueReply{Domain: string(domain), Revision: snapshot.Revision, Sequence: sequence, Value: value}
	}
	if err := parts.finish(reply); err != nil && parts.number == 0 {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func readProjection[T any](response *http.Response) (T, projectionBodies, error) {
	var reader projectionReader
	if response.Header.Get("Content-Type") != projectionType {
		value, err := decodeResponse[T](response, projectionLimit)
		return value, reader.bodies, err
	}
	defer response.Body.Close()
	var value T
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(nil, 2*partBytes)
	for scanner.Scan() {
		data, err := reader.accept(scanner.Bytes())
		if err != nil {
			return value, projectionBodies{}, err
		}
		if data != nil {
			if err := json.Unmarshal(data, &value); err != nil {
				return value, projectionBodies{}, err
			}
			if scanner.Scan() {
				return value, projectionBodies{}, errInvalidProjection
			}
			return value, reader.bodies, scanner.Err()
		}
	}
	if err := scanner.Err(); err != nil {
		return value, projectionBodies{}, err
	}
	return value, projectionBodies{}, io.ErrUnexpectedEOF
}

func readState(response *http.Response, cached []contracts.File) (wire.DomainValueReply, error) {
	reply, bodies, err := readProjection[wire.DomainValueReply](response)
	if err != nil {
		return wire.DomainValueReply{}, err
	}
	if len(bodies.files) == 0 && len(bodies.messages) == 0 && len(bodies.changes) == 0 && contracts.Domain(reply.Domain) != contracts.DomainFiles {
		return reply, nil
	}
	var state contracts.Snapshot
	var field any
	switch contracts.Domain(reply.Domain) {
	case contracts.DomainFiles:
		field = &state.Files
	case contracts.DomainMessages:
		field = &state.Messages
	case contracts.DomainChanges:
		field = &state.Changes
	default:
		return wire.DomainValueReply{}, errInvalidProjection
	}
	if err := json.Unmarshal(reply.Value, field); err != nil {
		return wire.DomainValueReply{}, err
	}
	if err := bodies.restore(&state, cached); err != nil {
		return wire.DomainValueReply{}, err
	}
	reply.Value, err = json.Marshal(field)
	return reply, err
}
