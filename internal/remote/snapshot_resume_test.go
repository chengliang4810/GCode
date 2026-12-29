package remote

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/remote/wire"
)

func TestSnapshotTagBindsAuthorizedContent(t *testing.T) {
	data := domainData()
	data.Messages["session00007"][0].Blocks[0].Text = strings.Repeat("a", partBytes+1)
	data.Files = []contracts.File{{ID: "file", Content: "file one", Loaded: true, Kind: "file", Version: contracts.FileVersion([]byte("file one"))}}
	data.Changes = []contracts.Change{{OldContent: strings.Repeat("b", partBytes+1)}}
	event := contracts.Event{Kind: contracts.EventSnapshot, Revision: data.Revision, Sequence: 150, Snapshot: &data}
	req := httptest.NewRequest(http.MethodGet, "/v1/events?sessionId=a", nil)
	req.Header.Set("Last-Event-ID", "host:150")
	req.Header.Set(snapshotTagHeader, "want")
	send := func(r *http.Request, epoch string, e contracts.Event) wire.Frame {
		t.Helper()
		ch := make(chan contracts.Event, 1)
		ch <- e
		close(ch)
		out := httptest.NewRecorder()
		Server{}.writeEvents(out, r, epoch, nil, ch, nil)
		scan := bufio.NewScanner(out.Body)
		scan.Buffer(nil, projectionLimit)
		var parts projectionReader
		var frame wire.Frame
		for scan.Scan() {
			line, ok := strings.CutPrefix(scan.Text(), "data: ")
			if !ok {
				continue
			}
			raw := []byte(line)
			if strings.HasPrefix(line, `{"part":`) {
				var err error
				raw, err = parts.accept(raw)
				if err != nil {
					t.Fatal(err)
				}
				if raw == nil {
					continue
				}
			}
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatal(err)
			}
		}
		if scan.Err() != nil || frame.Kind != contracts.EventSnapshot {
			t.Fatalf("no snapshot: %v", scan.Err())
		}
		if frame.Snapshot == nil && parts.number != 0 {
			t.Fatal("compact frame sent body segments")
		}
		return frame
	}
	first := send(req, "host", event)
	if first.Snapshot == nil || first.SnapshotTag == "" {
		t.Fatal("missing initial full snapshot")
	}
	req.Header.Set(snapshotTagHeader, first.SnapshotTag)
	req.Header.Set(fileVersionsHeader, fileKey(data.Files[0]))
	if same := send(req, "host", event); same.Snapshot != nil || same.SnapshotTag != first.SnapshotTag {
		t.Fatal("unchanged view retransmitted")
	}
	for _, name := range []string{"message", "diff", "metadata", "file", "cursor", "other epoch", "other scope", "other device", "no opt-in"} {
		t.Run(name, func(t *testing.T) {
			r := req.Clone(t.Context())
			epoch := "host"
			next := contracts.CloneSnapshot(data)
			e := event
			e.Snapshot = &next
			switch name {
			case "message":
				next.Messages["session00007"][0].Blocks[0].Text += "!"
			case "diff":
				next.Changes[0].OldContent += "!"
			case "metadata":
				next.Sessions[0].Title = "new"
			case "file":
				next.Files[0].Content = "file two"
			case "cursor":
				r.Header.Set("Last-Event-ID", "host:0")
			case "other epoch":
				epoch = "new"
			case "other scope":
				r.URL.RawQuery = "sessionId=b"
			case "other device":
				r = r.WithContext(context.WithValue(r.Context(), requestDeviceKey{}, Device{ID: "another", Scope: hostauth.Read}))
			case "no opt-in":
				r.Header.Del(snapshotTagHeader)
			}
			f := send(r, epoch, e)
			if f.Snapshot == nil || name == "no opt-in" && f.SnapshotTag != "" {
				t.Fatal("expected full transfer")
			}
		})
	}
}

func TestSnapshotResumeRejectsReplacedMirror(t *testing.T) {
	fixture := serveTestHost(t, openSnapshotHost(t, domainData()))
	const id = "session00007"
	var attempts atomic.Int32
	checking, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/events" {
			tag := r.Header.Get(snapshotTagHeader)
			switch n := attempts.Add(1); n {
			case 1, 3:
				if tag != "want" {
					t.Errorf("request %d reused an invalid snapshot", n)
				}
			case 2, 4:
				if len(tag) != 64 {
					t.Errorf("request %d did not validate", n)
				}
				if n == 2 {
					close(checking)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
			}
		}
		fixture.handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	c, err := NewClient(server.URL, fixture.tokens[hostauth.Read])
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), eventReadTimeout)
	defer cancel()
	events, err := c.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	next := streamEvents(t, events)
	snapshot := func() {
		t.Helper()
		f := next()
		if f.Snapshot == nil || len(f.Snapshot.Messages[id]) != 1 || f.Snapshot.Messages[id][0].Blocks[0].Text != "hello" {
			t.Fatalf("missing scoped history: %s", f.Kind)
		}
		f.Snapshot.Messages[id][0].Blocks[0].Text = "consumer edit"
	}
	snapshot()
	for i := 0; i < 2; i++ {
		server.CloseClientConnections()
		if next().Kind != contracts.EventConnectionDisconnected {
			t.Fatal("missing offline")
		}
		if i == 0 {
			select {
			case <-checking:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if _, err := c.Snapshot(ctx); err != nil {
				t.Fatal(err)
			}
			close(release)
		}
		if f := next(); f.Kind != contracts.EventConnectionConnected || attempts.Load() != int32(3+i) {
			t.Fatalf("unexpected recovery: %s on attempt %d, round %d", f.Kind, attempts.Load(), i)
		}
		snapshot()
	}
	title := "edited after reconnect"
	if err := fixture.core.UpdateSession(ctx, contracts.UpdateSession{ID: id, Title: &title}); err != nil {
		t.Fatal(err)
	}
	if f := next(); f.Update == nil {
		t.Fatalf("missing update after reuse: %s", f.Kind)
	}
	local := c.LocalSnapshot()
	if local.Sessions[local.SessionIndex(id)].Title != title || local.Messages[id][0].Blocks[0].Text != "hello" {
		t.Fatal("stale or aliased mirror")
	}
}

func TestSnapshotResumeRevokedDevice(t *testing.T) {
	fixture := newAuthzHost(t)
	server := httptest.NewServer(fixture.handler)
	defer server.Close()
	token := fixture.tokens[hostauth.Read]
	device, err := fixture.devices.Authorize(token)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	stream, err := client.openEventStream(t.Context(), "/v1/events", eventCursor{}, eventReadTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	_, cursor, err := stream.readEvent(bufio.NewScanner(stream))
	if err != nil || stream.tag == "" {
		t.Fatalf("missing tag: %v", err)
	}
	if err := fixture.devices.Revoke(device.ID); err != nil {
		t.Fatal(err)
	}
	req, err := eventStreamRequest(t.Context(), server.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Last-Event-ID", cursor)
	req.Header.Set(snapshotTagHeader, stream.tag)
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked reconnect returned %d", res.StatusCode)
	}
}

func TestSnapshotResumeRejectsUnconfirmedFrame(t *testing.T) {
	for _, id := range []string{"", "host:7", "other:8", "host:8"} {
		b := clientEventStream{epoch: "host", offered: eventCursor{id: "host:8", tag: strings.Repeat("a", 64)}}
		raw := fmt.Sprintf("id: %s\ndata: {\"kind\":\"snapshot\",\"sequence\":8,\"snapshotTag\":\"%s\"}\n\n", id, strings.Repeat("b", 64))
		if _, _, err := b.readEvent(bufio.NewScanner(strings.NewReader(raw))); err == nil {
			t.Fatal("accepted wrong confirmation")
		}
	}
}

func TestSnapshotResumeInterruptedInitialTransfer(t *testing.T) {
	const id = "session00007"
	data := domainData()
	text := strings.Repeat("a", partBytes+1)
	data.Messages[id][0].Blocks[0].Text = text
	fixture := serveTestHost(t, openSnapshotHost(t, data))
	var attempts atomic.Int32
	edited := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/events" {
			n := attempts.Add(1)
			if n == 3 {
				select {
				case <-edited:
				case <-r.Context().Done():
					return
				}
			}
			if n <= 2 {
				if r.Header.Get("Last-Event-ID") != "" || r.Header.Get(snapshotTagHeader) != "want" {
					t.Error("incomplete initial snapshot was advertised")
				}
				if n == 1 {
					w = &interruptProjection{ResponseWriter: w}
				}
			}
		}
		fixture.handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, fixture.tokens[hostauth.Read])
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	client.http.Transport.(*http.Transport).DisableCompression = true
	events, err := client.Subscribe(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	next := streamEvents(t, events)
	if next().Kind != contracts.EventConnectionDisconnected || next().Kind != contracts.EventConnectionConnected {
		t.Fatal("expected a single recovery after the partial transfer")
	}
	full := next()
	if full.Snapshot == nil || len(full.Snapshot.Messages[id]) != 1 || full.Snapshot.Messages[id][0].Blocks[0].Text != text {
		t.Fatal("initial snapshot not restored in full")
	}
	server.CloseClientConnections()
	if next().Kind != contracts.EventConnectionDisconnected {
		t.Fatal("expected offline")
	}
	title := "changed offline"
	if err := fixture.core.UpdateSession(t.Context(), contracts.UpdateSession{ID: id, Title: &title}); err != nil {
		t.Fatal(err)
	}
	close(edited)
	if next().Kind != contracts.EventConnectionConnected {
		t.Fatal("missing reconnect")
	}
	for {
		f := next()
		if f.Snapshot == nil {
			continue
		}
		i := f.Snapshot.SessionIndex(id)
		if i < 0 || f.Snapshot.Sessions[i].Title != title || len(f.Snapshot.Messages[id]) != 1 || f.Snapshot.Messages[id][0].Blocks[0].Text != text {
			t.Fatal("reused stale snapshot after an offline edit")
		}
		break
	}
}
