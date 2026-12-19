package remote

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
)

// gzipFrameBudget is the R9 budget for one frame on a loopback connection. A
// writer that buffers a frame instead of flushing it misses this by a whole
// buffer, not by a few milliseconds.
const gzipFrameBudget = 50 * time.Millisecond

// patchStreamCore hands every subscription its own channel, so a test can push
// frames into exactly the connection it is watching, and reports the cursor a
// resuming subscription asked for.
type patchStreamCore struct {
	contracts.Service
	streams chan chan contracts.Event
	cursors chan uint64
}

func newPatchStreamCore() *patchStreamCore {
	return &patchStreamCore{streams: make(chan chan contracts.Event, 8), cursors: make(chan uint64, 8)}
}

func (c *patchStreamCore) Subscribe(context.Context, ...string) (<-chan contracts.Event, error) {
	return c.next(), nil
}

func (c *patchStreamCore) SubscribeFrom(_ context.Context, after uint64, _ ...string) (<-chan contracts.Event, error) {
	c.cursors <- after
	return c.next(), nil
}

func (c *patchStreamCore) next() chan contracts.Event {
	events := make(chan contracts.Event, 8)
	c.streams <- events
	return events
}

func patchStreamServer(t *testing.T) (*patchStreamCore, *httptest.Server, string) {
	t.Helper()
	core := newPatchStreamCore()
	devices, token := testPairedDevices(t, ScopeAdmin)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	return core, host, token
}

type eventDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (w *eventDeadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

func TestEventStreamClearsWriteDeadlineAfterFlush(t *testing.T) {
	stream := make(chan contracts.Event, 1)
	stream <- contracts.Event{Kind: "snapshot"}
	close(stream)
	// Return the preloaded stream when the handler subscribes.
	devices, token := testPairedDevices(t, ScopeAdmin)
	handler, err := (Server{Core: fixedEventStream{events: stream}, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	request, err := eventStreamRequest(t.Context(), "http://localhost", token, "gzip")
	if err != nil {
		t.Fatal(err)
	}
	writer := &eventDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(writer, request)
	if writer.Code != http.StatusOK || !writer.Flushed {
		t.Fatalf("event stream did not flush: status=%d", writer.Code)
	}
	if got := writer.deadlines; len(got) != 2 || got[0].IsZero() || !got[1].IsZero() {
		t.Fatalf("want a write deadline followed by a clear, got %v", got)
	}
}

type fixedEventStream struct {
	contracts.Service
	events <-chan contracts.Event
}

func (s fixedEventStream) Subscribe(context.Context, ...string) (<-chan contracts.Event, error) {
	return s.events, nil
}

// eventStreamClient never adds Accept-Encoding on its own, so a test states the
// encoding it wants and reads exactly those bytes.
func eventStreamClient() *http.Client {
	return &http.Client{
		Transport:     &http.Transport{DisableCompression: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func eventStreamRequest(ctx context.Context, host, token, acceptEncoding string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/v1/events", nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	request.Header.Set("Authorization", "Bearer "+token)
	if acceptEncoding != "" {
		request.Header.Set("Accept-Encoding", acceptEncoding)
	}
	return request, nil
}

// awaitStream returns the core-side channel of the subscription that just
// started. The handler subscribes before it writes anything, so a test can push
// the first frame and release the response header at the same time.
func awaitStream(t *testing.T, core *patchStreamCore) chan contracts.Event {
	t.Helper()
	select {
	case stream := <-core.streams:
		return stream
	case <-time.After(5 * time.Second):
		t.Fatal("the subscription never reached the core")
		return nil
	}
}

// openStream dials the event stream with a bare HTTP client and pushes the frame
// that releases the response header. The duration is how long that first frame
// took to arrive.
func openStream(t *testing.T, core *patchStreamCore, host, token, acceptEncoding string, first contracts.Event) (*http.Response, chan contracts.Event, time.Duration) {
	t.Helper()
	request, err := eventStreamRequest(t.Context(), host, token, acceptEncoding)
	if err != nil {
		t.Fatal(err)
	}
	type answer struct {
		response *http.Response
		err      error
	}
	answers := make(chan answer, 1)
	go func() {
		response, err := eventStreamClient().Do(request)
		answers <- answer{response, err}
	}()
	stream := awaitStream(t, core)
	started := time.Now()
	stream <- first
	select {
	case got := <-answers:
		if got.err != nil {
			t.Fatalf("event stream request failed: %v", got.err)
		}
		t.Cleanup(func() { _ = got.response.Body.Close() })
		return got.response, stream, time.Since(started)
	case <-time.After(5 * time.Second):
		t.Fatal("no response header: the first frame was never flushed")
		return nil, nil, 0
	}
}

// subscribeStream subscribes through the bundled client, which requests gzip by
// way of its transport, and waits until the subscription is established.
func subscribeStream(t *testing.T, client *Client, core *patchStreamCore, first contracts.Event) (<-chan contracts.Event, chan contracts.Event) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	type answer struct {
		events <-chan contracts.Event
		err    error
	}
	answers := make(chan answer, 1)
	go func() {
		events, err := client.Subscribe(ctx)
		answers <- answer{events, err}
	}()
	stream := awaitStream(t, core)
	stream <- first
	select {
	case got := <-answers:
		if got.err != nil {
			t.Fatalf("subscribe failed: %v", got.err)
		}
		return got.events, stream
	case <-time.After(5 * time.Second):
		t.Fatal("the subscription never answered")
		return nil, nil
	}
}

func streamEvents(t *testing.T, events <-chan contracts.Event) func() contracts.Event {
	t.Helper()
	return func() contracts.Event {
		t.Helper()
		select {
		case event, open := <-events:
			if !open {
				t.Fatal("subscription closed")
			}
			return event
		case <-time.After(10 * time.Second):
			t.Fatal("no event reached the subscriber")
			return contracts.Event{}
		}
	}
}

// sseFrames turns a stream into a channel of data payloads, so a test can put a
// deadline on a single frame instead of blocking the whole test on a read.
type sseFrames struct{ data chan string }

func framesOf(body io.Reader) *sseFrames {
	frames := &sseFrames{data: make(chan string, 16)}
	go func() {
		defer close(frames.data)
		scanner := bufio.NewScanner(body)
		scanner.Buffer(make([]byte, 4096), 8<<20)
		for scanner.Scan() {
			if payload, found := strings.CutPrefix(scanner.Text(), "data: "); found {
				frames.data <- payload
			}
		}
	}()
	return frames
}

func (f *sseFrames) next(t *testing.T, within time.Duration) string {
	t.Helper()
	select {
	case payload, open := <-f.data:
		if !open {
			t.Fatal("the event stream ended before the expected frame")
		}
		return payload
	case <-time.After(within):
		t.Fatalf("no frame within %v: the server held it in a buffer instead of flushing it", within)
		return ""
	}
}

func decodeFrame(t *testing.T, payload string) contracts.Event {
	t.Helper()
	var frame wire.Frame
	if err := json.Unmarshal([]byte(payload), &frame); err != nil {
		t.Fatalf("frame is not valid JSON after inflating: %v (%q)", err, payload)
	}
	return frame.Native()
}

func sessionsPatch(t *testing.T, revision, sequence uint64, sessions []contracts.Session) wire.PatchSet {
	t.Helper()
	value, err := json.Marshal(sessions)
	if err != nil {
		t.Fatal(err)
	}
	return wire.PatchSet{Revision: revision, Sequence: sequence, Base: revision - 1,
		Domains: []wire.DomainPatch{{Domain: contracts.DomainSessions, Value: value}}}
}

func sessionFrame(t *testing.T, revision, sequence uint64, title string) contracts.Event {
	t.Helper()
	patch := sessionsPatch(t, revision, sequence, []contracts.Session{{ID: "s1", Title: title}})
	return contracts.Event{Kind: "session.renamed", Sequence: sequence, Revision: revision, Update: &patch}
}

// R9：声明 gzip 的请求收到 Content-Encoding: gzip，且每一帧写完立刻可见，
// 不等压缩块攒满。
func TestEventGzipFlushesEveryFrame(t *testing.T) {
	t.Parallel()
	core, host, token := patchStreamServer(t)
	response, stream, firstArrival := openStream(t, core, host.URL, token, "gzip", sessionFrame(t, 6, 1, "First"))
	if got := response.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if firstArrival > gzipFrameBudget {
		t.Fatalf("the first frame took %v, over the %v single-frame budget", firstArrival, gzipFrameBudget)
	}
	inflater, err := gzip.NewReader(response.Body)
	if err != nil {
		t.Fatalf("the event stream is not a gzip stream: %v", err)
	}
	frames := framesOf(inflater)
	first := decodeFrame(t, frames.next(t, 5*time.Second))
	if first.Update.(*wire.PatchSet) == nil || first.Update.(*wire.PatchSet).Revision != 6 || len(first.Update.(*wire.PatchSet).Domains) != 1 ||
		first.Update.(*wire.PatchSet).Domains[0].Domain != contracts.DomainSessions {
		t.Fatalf("the first frame lost its patch: %+v", first)
	}
	for sequence := uint64(2); sequence <= 3; sequence++ {
		revision := 5 + sequence
		started := time.Now()
		stream <- sessionFrame(t, revision, sequence, "Later")
		event := decodeFrame(t, frames.next(t, 5*time.Second))
		if elapsed := time.Since(started); elapsed > gzipFrameBudget {
			t.Fatalf("frame %d took %v, over the %v single-frame budget", sequence, elapsed, gzipFrameBudget)
		}
		if event.Update == nil || event.Update.(*wire.PatchSet).Revision != revision {
			t.Fatalf("frame %d lost its patch: %+v", sequence, event)
		}
	}
}

// 没有声明 gzip 的请求保持 SSE 明文，客户端不需要猜编码。
func TestEventGzipSkippedWithoutAcceptEncoding(t *testing.T) {
	t.Parallel()
	core, host, token := patchStreamServer(t)
	response, stream, _ := openStream(t, core, host.URL, token, "",
		contracts.Event{Kind: "snapshot", Sequence: 1, Revision: 1, Snapshot: &contracts.Snapshot{Revision: 1}})
	if got := response.Header.Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q for a request that stated no encoding", got)
	}
	frames := framesOf(response.Body)
	if event := decodeFrame(t, frames.next(t, 5*time.Second)); event.Kind != "snapshot" {
		t.Fatalf("first frame = %+v", event)
	}
	stream <- sessionFrame(t, 2, 2, "Plain")
	if event := decodeFrame(t, frames.next(t, 5*time.Second)); event.Update == nil || event.Update.(*wire.PatchSet).Revision != 2 {
		t.Fatalf("second frame = %+v", event)
	}
}

// 显式声明了 Accept-Encoding 的调用方要自己解压：Transport 不再代劳，
// 客户端必须把压缩流还原成帧，否则一个字节也解析不出来。
func TestEventGzipClientInflatesExplicitlyEncodedStream(t *testing.T) {
	t.Parallel()
	client, err := NewClient("https://fixture.invalid", strings.Repeat("x", 24))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := io.WriteString(writer, "id: host:1\ndata: {\"kind\":\"snapshot\",\"revision\":1,\"snapshot\":{\"revision\":1}}\n\n"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	client.http.Transport = subscriptionTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK,
			Header: http.Header{"Content-Encoding": {"gzip"}},
			Body:   io.NopCloser(bytes.NewReader(compressed.Bytes()))}, nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-events:
		if event.Snapshot == nil || event.Snapshot.Revision != 1 {
			t.Fatalf("frame from a compressed stream = %+v", event)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the client did not inflate an explicitly requested gzip stream")
	}
	cancel()
	for range events {
	}
	if state := client.LocalSnapshot(); state.Revision != 1 {
		t.Fatalf("mirror revision = %d, want the decoded snapshot's 1", state.Revision)
	}
}

func TestEventGzipAcceptEncodingParsing(t *testing.T) {
	t.Parallel()
	for header, want := range map[string]bool{
		"":                  false,
		"identity":          false,
		"gzip":              true,
		"GZIP":              true,
		"br, gzip":          true,
		"gzip;q=0":          false,
		"gzip;q=0.0, br":    false,
		"br":                false,
		"deflate, x-gzip":   false,
		" gzip ; q=1.000 ":  true,
		"gzip;q=0, deflate": false,
	} {
		if got := acceptsGzip(header); got != want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", header, got, want)
		}
	}
}

// 客户端把补丁落到自己的快照副本上：重放同一帧是幂等的，流不中断，
// 整份快照帧仍然替换基线。
func TestPatchStreamForwardsAndAppliesPatches(t *testing.T) {
	t.Parallel()
	core, host, token := patchStreamServer(t)
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	snapshot := contracts.Snapshot{Revision: 5, Sessions: []contracts.Session{{ID: "s1", Title: "Original"}}}
	events, stream := subscribeStream(t, client, core,
		contracts.Event{Kind: "snapshot", Sequence: 1, Revision: 5, Snapshot: &snapshot})
	next := streamEvents(t, events)
	if event := next(); event.Snapshot == nil || event.Snapshot.Revision != 5 {
		t.Fatalf("first frame = %+v", event)
	}
	patched := sessionsPatch(t, 6, 2, []contracts.Session{{ID: "s1", Title: "Patched"}})
	stream <- contracts.Event{Kind: "session.renamed", Sequence: 2, Revision: 6, Update: &patched}
	if event := next(); event.Update == nil || event.Update.(*wire.PatchSet).Revision != 6 {
		t.Fatalf("a patch frame must reach the subscriber unchanged: %+v", event)
	}
	// The same frame again is what a reconnect replay looks like: applied once,
	// delivered again, never an error and never a stopped stream.
	stream <- contracts.Event{Kind: "connection.replay", Sequence: 2, Revision: 6, Update: &patched}
	if event := next(); event.Kind != "connection.replay" || event.Error != "" {
		t.Fatalf("a replayed frame was reported as a failure: %+v", event)
	}
	later := sessionsPatch(t, 7, 3, []contracts.Session{{ID: "s1", Title: "Later"}})
	stream <- contracts.Event{Kind: "session.renamed", Sequence: 3, Revision: 7, Update: &later}
	next()
	state := client.LocalSnapshot()
	if state.Revision != 7 || len(state.Sessions) != 1 || state.Sessions[0].Title != "Later" {
		t.Fatalf("local snapshot = rev %d %+v, want revision 7 with the last title", state.Revision, state.Sessions)
	}
	// The accessor hands out a copy: a caller cannot reach into the mirror.
	state.Sessions[0].Title = "mutated by the caller"
	if again := client.LocalSnapshot(); again.Sessions[0].Title != "Later" {
		t.Fatal("LocalSnapshot exposed the client's own mirror")
	}
	// A whole snapshot frame replaces the baseline outright.
	rebased := contracts.Snapshot{Revision: 20, Sessions: []contracts.Session{{ID: "s2", Title: "Rebased"}}}
	stream <- contracts.Event{Kind: "snapshot", Sequence: 4, Revision: 20, Snapshot: &rebased}
	next()
	if state := client.LocalSnapshot(); state.Revision != 20 || len(state.Sessions) != 1 || state.Sessions[0].ID != "s2" {
		t.Fatalf("the snapshot frame did not replace the mirror: rev %d %+v", state.Revision, state.Sessions)
	}
}

// 不能应用的帧必须如实上报，而不是被静默丢掉，且不能中断整条流。
func TestPatchStreamReportsUnappliableFrames(t *testing.T) {
	t.Parallel()
	core, host, token := patchStreamServer(t)
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	snapshot := contracts.Snapshot{Revision: 3, Sessions: []contracts.Session{{ID: "s1", Title: "Original"}}}
	events, stream := subscribeStream(t, client, core,
		contracts.Event{Kind: "snapshot", Sequence: 1, Revision: 3, Snapshot: &snapshot})
	next := streamEvents(t, events)
	next()
	unknown := wire.PatchSet{Revision: 4, Sequence: 2, Base: 3,
		Domains: []wire.DomainPatch{{Domain: "not-a-section", Value: json.RawMessage(`[]`)}}}
	stream <- contracts.Event{Kind: "settings.changed", Sequence: 2, Revision: 4, Update: &unknown}
	reported := next()
	if reported.Kind != "error" || !strings.Contains(reported.Error, "not-a-section") {
		t.Fatalf("an unappliable frame was not reported: %+v", reported)
	}
	if state := client.LocalSnapshot(); state.Revision != 3 || state.Sessions[0].Title != "Original" {
		t.Fatalf("a rejected patch changed the mirror: rev %d %+v", state.Revision, state.Sessions)
	}
	// The stream keeps running: the next frame is applied normally.
	recovered := sessionsPatch(t, 5, 3, []contracts.Session{{ID: "s1", Title: "After the error"}})
	stream <- contracts.Event{Kind: "session.renamed", Sequence: 3, Revision: 5, Update: &recovered}
	if event := next(); event.Update == nil {
		t.Fatalf("the stream stopped after an unappliable frame: %+v", event)
	}
	if state := client.LocalSnapshot(); state.Revision != 5 || state.Sessions[0].Title != "After the error" {
		t.Fatalf("mirror after recovery = rev %d %+v", state.Revision, state.Sessions)
	}
}

// 断线后按 Last-Event-ID 续接，续接之前已经应用过的补丁不会重放成两份状态。
func TestEventResumeContinuesAfterDisconnect(t *testing.T) {
	t.Parallel()
	core, host, token := patchStreamServer(t)
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	snapshot := contracts.Snapshot{Revision: 5, Sessions: []contracts.Session{{ID: "s1", Title: "Original"}}}
	events, stream := subscribeStream(t, client, core,
		contracts.Event{Kind: "snapshot", Sequence: 7, Revision: 5, Snapshot: &snapshot})
	next := streamEvents(t, events)
	if event := next(); event.Snapshot == nil {
		t.Fatalf("first frame = %+v", event)
	}
	stream <- sessionFrame(t, 6, 8, "Before the break")
	if event := next(); event.Update == nil {
		t.Fatalf("patch frame = %+v", event)
	}
	close(stream)
	if event := next(); event.Kind != "connection.disconnected" {
		t.Fatalf("a dropped stream must announce itself: %+v", event)
	}
	select {
	case cursor := <-core.cursors:
		if cursor != 8 {
			t.Fatalf("resumed from cursor %d, want the last delivered sequence 8", cursor)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the client did not resume after the stream broke")
	}
	resumed := awaitStream(t, core)
	resumed <- sessionFrame(t, 6, 8, "Before the break")
	resumed <- sessionFrame(t, 7, 9, "After the break")
	if event := next(); event.Kind != "connection.connected" {
		t.Fatalf("reconnect announcement = %+v", event)
	}
	if event := next(); event.Update == nil || event.Update.(*wire.PatchSet).Revision != 6 {
		t.Fatalf("replayed frame = %+v", event)
	}
	if event := next(); event.Update == nil || event.Update.(*wire.PatchSet).Revision != 7 {
		t.Fatalf("post-resume frame = %+v", event)
	}
	if state := client.LocalSnapshot(); state.Revision != 7 || state.Sessions[0].Title != "After the break" {
		t.Fatalf("mirror after resuming = rev %d %+v", state.Revision, state.Sessions)
	}
}
