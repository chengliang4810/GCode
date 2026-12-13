package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
)

// recordingCore is a countable contracts.Service: it records every command that
// reaches the core, which is how these tests assert "executed once" without
// depending on any business side effect.
type recordingCore struct {
	mu       sync.Mutex
	executed []contracts.Command
	failure  error
	// gate, when set, holds every Execute open until it is closed, so a test can
	// keep a first submission in flight and observe how a second one behaves.
	gate    chan struct{}
	entered chan struct{}
}

func (c *recordingCore) Execute(_ context.Context, command contracts.Command) error {
	c.mu.Lock()
	gate, entered := c.gate, c.entered
	c.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if gate != nil {
		<-gate
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.executed = append(c.executed, command)
	return c.failure
}

// hold makes Execute block after announcing that it started, which is the only
// way to test the in-flight window deterministically.
func (c *recordingCore) hold() (gate chan struct{}, started <-chan struct{}) {
	g := make(chan struct{})
	entered := make(chan struct{}, idempotencyEntries+1)
	c.mu.Lock()
	c.gate, c.entered = g, entered
	c.mu.Unlock()
	return g, entered
}

func (c *recordingCore) release() {
	c.mu.Lock()
	c.gate, c.entered = nil, nil
	c.mu.Unlock()
}

func (c *recordingCore) Bootstrap(context.Context) (contracts.Snapshot, error) {
	return contracts.Snapshot{}, nil
}

func (c *recordingCore) Snapshot(context.Context, ...string) (contracts.Snapshot, error) {
	return contracts.Snapshot{}, nil
}

// Subscribe keeps one stream open and opens with a snapshot frame. The server
// registers the receipt subscriber before it reads from a stream, so a client
// that has seen this frame can no longer race a receipt it caused.
func (c *recordingCore) Subscribe(context.Context, ...string) (<-chan contracts.Event, error) {
	events := make(chan contracts.Event, 1)
	events <- contracts.Event{Kind: "snapshot"}
	return events, nil
}

func (c *recordingCore) Close() error { return nil }

func (c *recordingCore) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.executed)
}

func (c *recordingCore) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.failure = err
}

// testClock exercises expiry without sleeping.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// commandHost is one listener over the recording core with a control device, the
// scope POST /v1/commands requires.
type commandHost struct {
	server *httptest.Server
	client *Client
	core   *recordingCore
	clock  *testClock
	token  string
}

func newCommandHost(t *testing.T) *commandHost {
	t.Helper()
	core := &recordingCore{}
	clock := &testClock{now: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)}
	devices, token := testPairedDevices(t, ScopeControl)
	return startCommandHost(t, Server{Core: core, Devices: devices, Now: clock.Now}, core, clock, token)
}

func startCommandHost(t *testing.T, config Server, core *recordingCore, clock *testClock, token string) *commandHost {
	t.Helper()
	handler, err := config.Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return &commandHost{server: server, client: client, core: core, clock: clock, token: token}
}

// textCommand is a command shape the ledger only has to fingerprint; the
// recording core never validates it.
func textCommand(text string) contracts.Command {
	return contracts.Command{Kind: "session.rename", ID: "s1", Text: text}
}

func TestCommandEnvelopeRejectedBeforeDispatch(t *testing.T) {
	host := newCommandHost(t)
	for _, kind := range []string{
		"settings.update", "storage.change", "background.remove", "plugins.install",
		"provider.save", "resource.skill.save", "team.template.delete", "automation.save",
		"workflow.save", "privacy.model.download", "device.rename", "future.action",
	} {
		status, _ := host.submit(t, contracts.CommandSubmission{CommandID: kind, Command: contracts.Command{Kind: kind}})
		if status != http.StatusForbidden {
			t.Errorf("control device: %s returned %d, want 403", kind, status)
		}
	}
	for _, suffix := range []string{"{}", "null", "x", strings.Repeat(" ", maxCommandBytes)} {
		body := `{"commandId":"one","command":{"kind":"session.rename","id":"s1","text":"updated"}}` + suffix
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, host.server.URL+"/v1/commands", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		response, err := host.client.send(request)
		if response != nil {
			response.Body.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "invalid-command") {
			t.Errorf("trailing data (%d bytes): %v", len(suffix), err)
		}
	}
	if n := host.core.count(); n != 0 {
		t.Errorf("rejected commands reached the core %d times", n)
	}
}

func TestCommandReplyMustMatchSubmission(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, commandReply{CommandID: "other", OK: true})
	}))
	defer server.Close()
	client := clientOn(server.URL, "", nil)
	defer client.Close()
	if err := client.ExecuteWithID(t.Context(), "original", textCommand("updated")); err == nil {
		t.Fatal("command accepted a receipt for another submission")
	}
}

// doPost submits one command submission over the real handler and leaves the
// response open so tests can inspect headers as well as the JSON body.
func (h *commandHost) doPost(submission contracts.CommandSubmission) (*http.Response, error) {
	payload, err := json.Marshal(submission)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, h.server.URL+"/v1/commands", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+h.token)
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	return h.server.Client().Do(request)
}

// post submits one command submission over the real handler: device token,
// protocol header and control scope are all part of the behaviour under test.
func (h *commandHost) post(submission contracts.CommandSubmission) (int, map[string]any, error) {
	response, err := h.doPost(submission)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		return response.StatusCode, nil, err
	}
	return response.StatusCode, body, nil
}

// submit is post for the test goroutine, where a transport failure is fatal.
func (h *commandHost) submit(t *testing.T, submission contracts.CommandSubmission) (int, map[string]any) {
	t.Helper()
	status, body, err := h.post(submission)
	if err != nil {
		t.Fatal(err)
	}
	return status, body
}

// sseFrame is one frame off the event stream: the cursor line (empty when the
// frame carried none) and the JSON payload.
type sseFrame struct {
	id     string
	data   []byte
	header http.Header
}

func (f sseFrame) event(t *testing.T) contracts.Event {
	t.Helper()
	var event contracts.Event
	if err := json.Unmarshal(f.data, &event); err != nil {
		t.Fatalf("frame %q is not an event: %v", f.data, err)
	}
	return event
}

// openStream subscribes over the real protocol, optionally scoped to sessions.
func (h *commandHost) openStream(t *testing.T, sessionIDs ...string) <-chan sseFrame {
	t.Helper()
	path := "/v1/events"
	if len(sessionIDs) > 0 {
		query := make(url.Values)
		for _, id := range sessionIDs {
			query.Add("sessionId", id)
		}
		path += "?" + query.Encode()
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+h.token)
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	response, err := h.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	frames := make(chan sseFrame, 16)
	go func() {
		defer close(frames)
		scanner := bufio.NewScanner(response.Body)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		var id string
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "id: "):
				id = strings.TrimPrefix(line, "id: ")
			case strings.HasPrefix(line, "data: "):
				frames <- sseFrame{id: id, data: []byte(strings.TrimPrefix(line, "data: ")), header: response.Header}
				// A frame that states no cursor must arrive with an empty id, so
				// the assertion "the receipt did not advance the cursor" is real.
				id = ""
			}
		}
	}()
	return frames
}

// receiptQuiet is how long a stream has to stay silent to prove a receipt was
// not delivered to it.
const receiptQuiet = 300 * time.Millisecond

func nextFrame(t *testing.T, frames <-chan sseFrame) sseFrame {
	t.Helper()
	select {
	case frame, ok := <-frames:
		if !ok {
			t.Fatal("the event stream closed before the expected frame")
		}
		return frame
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for an event frame")
	}
	return sseFrame{}
}

func expectNoFrame(t *testing.T, frames <-chan sseFrame, what string) {
	t.Helper()
	select {
	case frame, ok := <-frames:
		if !ok {
			t.Fatalf("%s: the event stream closed", what)
		}
		t.Fatalf("%s: received a %q frame", what, frame.event(t).Kind)
	case <-time.After(receiptQuiet):
	}
}

// TestCommandIdempotencyReplaysExecuteOnce is gate R14: ten submissions of one
// commandId execute once, and every replay answers the first result.
func TestCommandIdempotencyReplaysExecuteOnce(t *testing.T) {
	host := newCommandHost(t)
	submission := contracts.CommandSubmission{CommandID: "c_replay", Command: textCommand("first")}
	status, body := host.submit(t, submission)
	if status != http.StatusAccepted || body["ok"] != true || body["replayed"] != nil {
		t.Fatalf("first submission = %d %+v", status, body)
	}
	for replay := 1; replay < 10; replay++ {
		status, body = host.submit(t, submission)
		if status != http.StatusOK || body["replayed"] != true || body["ok"] != true || body["commandId"] != "c_replay" {
			t.Fatalf("replay %d = %d %+v", replay, status, body)
		}
	}
	if got := host.core.count(); got != 1 {
		t.Fatalf("the core executed %d commands, want 1", got)
	}
}

func TestRemoteQuestionAnswerReachesCoreOnce(t *testing.T) {
	host := newCommandHost(t)
	submission := contracts.CommandSubmission{
		CommandID: "c_question_answer",
		Command: contracts.Command{
			Kind: "request.answer", SessionID: "s1", ID: "question1",
			QuestionAnswers: []contracts.QuestionAnswer{{Options: []string{"Deny"}}},
		},
	}
	for _, want := range []int{http.StatusAccepted, http.StatusOK} {
		if got, _ := host.submit(t, submission); got != want {
			t.Fatalf("submit status = %d, want %d", got, want)
		}
	}
	host.core.mu.Lock()
	defer host.core.mu.Unlock()
	if got := len(host.core.executed); got != 1 {
		t.Fatalf("core calls = %d, want 1", got)
	}
	got := host.core.executed[0]
	if got.Kind != "request.answer" || got.SessionID != "s1" || got.ID != "question1" || len(got.QuestionAnswers) != 1 || len(got.QuestionAnswers[0].Options) != 1 || got.QuestionAnswers[0].Options[0] != "Deny" {
		t.Fatalf("core received unexpected answer: %+v", got)
	}
}

func TestCommandMessageRetriesUseTheSendRequestID(t *testing.T) {
	host := newCommandHost(t)
	send := &contracts.SendRequest{SessionID: "s1", Text: "message", RequestID: "one-send"}
	cmd := contracts.Command{Kind: "message.send", Send: send}
	for range 2 {
		if err := host.client.Execute(t.Context(), cmd); err != nil {
			t.Fatal(err)
		}
	}
	send.Text = "different"
	if err := host.client.Execute(t.Context(), cmd); err == nil || host.core.count() != 1 {
		t.Fatalf("reused request id: %v, executions=%d", err, host.core.count())
	}
}

func TestCommandIdempotencySurvivesHostRestart(t *testing.T) {
	core := &recordingCore{}
	clock := &testClock{now: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)}
	devices, token := testPairedDevices(t, ScopeControl)
	config := Server{Core: core, Devices: devices, Now: clock.Now}
	submission := contracts.CommandSubmission{CommandID: "c_restart", Command: textCommand("rename")}
	host := startCommandHost(t, config, core, clock, token)
	if status, body := host.submit(t, submission); status != http.StatusAccepted || body["ok"] != true {
		t.Fatalf("initial submission = %d %+v", status, body)
	}
	host.server.Close()
	clock.advance(8 * time.Hour)
	restored, err := OpenDevices(filepath.Dir(devices.path))
	if err != nil {
		t.Fatal(err)
	}
	config.Devices = restored
	host = startCommandHost(t, config, core, clock, token)
	if status, body := host.submit(t, submission); status != http.StatusOK || body["replayed"] != true || body["ok"] != true {
		t.Fatalf("restarted host = %d %+v", status, body)
	}
	submission.Command.Text = "different"
	if status, _ := host.submit(t, submission); status != http.StatusConflict {
		t.Fatalf("changed submission = %d", status)
	}
	if got := core.count(); got != 1 {
		t.Fatalf("core executed %d commands across two listeners, want 1", got)
	}
}

// TestCommandIdempotencyRequiresCommandID is the rule that there is no silent
// exemption: a submission without an id is refused instead of running unguarded.
func TestCommandIdempotencyRequiresCommandID(t *testing.T) {
	host := newCommandHost(t)
	status, body := host.submit(t, contracts.CommandSubmission{Command: textCommand("no id")})
	if status != http.StatusBadRequest || body["error"] != errCommandIDRequired.Error() {
		t.Fatalf("a submission without commandId = %d %+v", status, body)
	}
	if got := host.core.count(); got != 0 {
		t.Fatalf("the core executed %d commands for an id-less submission", got)
	}
}

// TestCommandIdempotencyRejectsConflictingBody is the other half of the key:
// the id names one submission, so reusing it for a different body is a conflict
// and runs nothing.
func TestCommandIdempotencyRejectsConflictingBody(t *testing.T) {
	host := newCommandHost(t)
	first := contracts.CommandSubmission{CommandID: "c_conflict", Command: textCommand("first")}
	if status, body := host.submit(t, first); status != http.StatusAccepted {
		t.Fatalf("first submission = %d %+v", status, body)
	}
	status, body := host.submit(t, contracts.CommandSubmission{CommandID: "c_conflict", Command: textCommand("second")})
	if status != http.StatusConflict || body["error"] != errCommandIDConflict.Error() {
		t.Fatalf("a conflicting body = %d %+v", status, body)
	}
	if got := host.core.count(); got != 1 {
		t.Fatalf("the core executed %d commands, want 1", got)
	}
	// The original body still replays: the conflict is about the body, not a
	// poisoned id.
	if status, body := host.submit(t, first); status != http.StatusOK || body["replayed"] != true {
		t.Fatalf("the original body after a conflict = %d %+v", status, body)
	}
}

// Only a retained ID inside the window is deduplicated.
func TestCommandIdempotencyExpiresAfterTTL(t *testing.T) {
	host := newCommandHost(t)
	submission := contracts.CommandSubmission{CommandID: "c_ttl", Command: textCommand("expiring")}
	if status, body := host.submit(t, submission); status != http.StatusAccepted {
		t.Fatalf("first submission = %d %+v", status, body)
	}
	host.clock.advance(idempotencyTTL - time.Second)
	if status, body := host.submit(t, submission); status != http.StatusOK || body["replayed"] != true {
		t.Fatalf("inside the window = %d %+v, want a replay", status, body)
	}
	host.clock.advance(2 * time.Second)
	status, body := host.submit(t, submission)
	if status != http.StatusAccepted || body["replayed"] != nil {
		t.Fatalf("after the window = %d %+v, want a fresh execution", status, body)
	}
	if got := host.core.count(); got != 2 {
		t.Fatalf("the core executed %d commands, want 2 (one per window)", got)
	}
}

// TestCommandIdempotencyEvictsOldestAtCapacity documents the other bound: 256
// rows, oldest insertion evicted, and an evicted id is a new command again.
func BenchmarkCommandLedgerAtCapacity(b *testing.B) {
	ledger := idempotencyLedger{dir: b.TempDir(), now: time.Now}
	for i := range idempotencyEntries {
		ledger.entries = append(ledger.entries, &idempotencyEntry{
			key: [32]byte{byte(i)}, at: time.Now(), outcome: idempotencyOutcome{status: claimAccepted},
		})
	}
	digest, err := commandDigest(textCommand("rename"))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		id := strconv.Itoa(i)
		if first, _, err := ledger.begin(b.Context(), id, digest); err != nil || !first {
			b.Fatalf("admission: first=%t err=%v", first, err)
		}
		if ledger.finish(id, idempotencyOutcome{status: claimAccepted}).status != claimAccepted {
			b.Fatal("failed to commit receipt")
		}
	}
}

func TestCommandIdempotencyEvictsOldestAtCapacity(t *testing.T) {
	host := newCommandHost(t)
	oldest := contracts.CommandSubmission{CommandID: "c_oldest", Command: textCommand("oldest")}
	if status, body := host.submit(t, oldest); status != http.StatusAccepted {
		t.Fatalf("the oldest submission = %d %+v", status, body)
	}
	for i := range idempotencyEntries {
		submission := contracts.CommandSubmission{CommandID: fmt.Sprintf("c_filler_%03d", i), Command: textCommand(fmt.Sprintf("filler %d", i))}
		if status, body := host.submit(t, submission); status != http.StatusAccepted {
			t.Fatalf("filler %d = %d %+v", i, status, body)
		}
	}
	// The ledger holds 256 rows and the oldest one just fell out of it.
	status, body := host.submit(t, oldest)
	if status != http.StatusAccepted || body["replayed"] != nil {
		t.Fatalf("an evicted id = %d %+v, want a fresh execution", status, body)
	}
	if got := host.core.count(); got != idempotencyEntries+2 {
		t.Fatalf("the core executed %d commands, want %d", got, idempotencyEntries+2)
	}
}

// TestCommandIdempotencyFullLedgerKeepsTheRequestedReplay distinguishes a
// replay from a new id. Pruning before lookup would evict the oldest row even
// when the caller was retrying that exact id, causing a duplicate side effect.
// The same id remains a conflict for a different body, while TTL expiry alone
// opens a new window for that id.
func TestCommandIdempotencyFullLedgerKeepsTheRequestedReplay(t *testing.T) {
	clock := &testClock{now: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)}
	ledger, err := testDevices(t).commandLedger(clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	digest := [32]byte{1}
	ids := make([]string, 0, idempotencyEntries)
	for index := 0; index < idempotencyEntries; index++ {
		id := fmt.Sprintf("full-%03d", index)
		first, _, err := ledger.begin(context.Background(), id, digest)
		if err != nil || !first {
			t.Fatalf("begin %q = first=%t err=%v, want a new row", id, first, err)
		}
		ledger.finish(id, idempotencyOutcome{status: claimAccepted, err: id})
		ids = append(ids, id)
	}

	first, outcome, err := ledger.begin(context.Background(), ids[0], digest)
	if err != nil || first || outcome.status != claimAccepted || outcome.err != ids[0] {
		t.Fatalf("full-ledger replay = first=%t outcome=%+v err=%v, want the saved result", first, outcome, err)
	}
	if first, _, err := ledger.begin(context.Background(), ids[0], [32]byte{2}); !errors.Is(err, errCommandIDConflict) || first {
		t.Fatalf("full-ledger conflicting replay = first=%t err=%v, want command-id-conflict", first, err)
	}
	clock.advance(idempotencyTTL)
	first, _, err = ledger.begin(context.Background(), ids[0], digest)
	if err != nil || !first {
		t.Fatalf("expired replay = first=%t err=%v, want a fresh execution", first, err)
	}
	ledger.finish(ids[0], idempotencyOutcome{status: claimAccepted})
}

// TestCommandIdempotencyBoundsInFlightRows protects the other side of the
// memory bound: an unresponsive core must not let unique command ids grow the
// ledger forever. In-flight rows stay owned by their first caller, so the next
// id is refused until one settles rather than being evicted and executed twice.
func TestCommandIdempotencyBoundsInFlightRows(t *testing.T) {
	ledger, err := testDevices(t).commandLedger(func() time.Time {
		return time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := [32]byte{1}
	ids := make([]string, 0, idempotencyEntries)
	for index := 0; index < idempotencyEntries; index++ {
		id := fmt.Sprintf("in-flight-%03d", index)
		first, _, err := ledger.begin(context.Background(), id, digest)
		if err != nil || !first {
			t.Fatalf("begin %q = first=%t err=%v, want a new row", id, first, err)
		}
		ids = append(ids, id)
	}
	if first, _, err := ledger.begin(context.Background(), "overflow", digest); !errors.Is(err, errCommandLedgerFull) || first {
		t.Fatalf("overflow begin = first=%t err=%v, want command-ledger-full", first, err)
	}
	ledger.mu.Lock()
	if got := len(ledger.entries); got != idempotencyEntries {
		ledger.mu.Unlock()
		t.Fatalf("ledger retained %d rows while full, want %d", got, idempotencyEntries)
	}
	ledger.mu.Unlock()

	// Once one owner settles, a new id can claim exactly that slot.
	ledger.finish(ids[0], idempotencyOutcome{status: claimAccepted})
	first, _, err := ledger.begin(context.Background(), "overflow", digest)
	if err != nil || !first {
		t.Fatalf("overflow after one settle = first=%t err=%v, want a new row", first, err)
	}
	for _, id := range ids[1:] {
		ledger.finish(id, idempotencyOutcome{status: claimAccepted})
	}
	ledger.finish("overflow", idempotencyOutcome{status: claimAccepted})
}

// TestCommandIdempotencyHTTPRefusesAnOverfullLedger exercises the public
// handler, including the retry hint a mobile client needs when every retained
// command is still executing.
func TestCommandIdempotencyHTTPRefusesAnOverfullLedger(t *testing.T) {
	host := newCommandHost(t)
	gate, started := host.core.hold()
	type result struct {
		status  int
		failure error
	}
	const submissions = idempotencyEntries
	results := make(chan result, submissions)
	var waiting sync.WaitGroup
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		close(gate)
		host.core.release()
	}
	defer release()

	// Admit one request only after the previous request has reached Execute. This
	// keeps the test deterministic on a busy Windows runner while still filling
	// the real HTTP handler's in-flight ledger.
	for index := range submissions {
		waiting.Add(1)
		go func(index int) {
			defer waiting.Done()
			status, _, failure := host.post(contracts.CommandSubmission{
				CommandID: fmt.Sprintf("http-full-%03d", index),
				Command:   textCommand(fmt.Sprintf("http-full-%03d", index)),
			})
			results <- result{status: status, failure: failure}
		}(index)
		select {
		case <-started:
			// The request is now in Execute and owns one ledger row.
		case <-time.After(5 * time.Second):
			release()
			waiting.Wait()
			t.Fatalf("full-ledger command %d did not reach the core", index)
		}
	}
	response, err := host.doPost(contracts.CommandSubmission{CommandID: "http-overflow", Command: textCommand("overflow")})
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusTooManyRequests || body["error"] != errCommandLedgerFull.Error() {
		t.Fatalf("full-ledger HTTP response = %d %+v, want 429 command-ledger-full", response.StatusCode, body)
	}
	if retryAfter := response.Header.Get("Retry-After"); retryAfter != "1" {
		t.Fatalf("full-ledger Retry-After = %q, want 1", retryAfter)
	}

	release()
	waiting.Wait()
	for index := 0; index < submissions; index++ {
		result := <-results
		if result.failure != nil {
			t.Fatalf("full-ledger submission %d failed: %v", index, result.failure)
		}
		if result.status != http.StatusAccepted {
			t.Fatalf("full-ledger submission %d status = %d, want 202", index, result.status)
		}
	}
	if got := host.core.count(); got != submissions {
		t.Fatalf("the core executed %d full-ledger commands, want %d", got, submissions)
	}
}

// TestCommandIdempotencyConcurrentReplays is the race the ledger exists for: ten
// simultaneous submissions of one id execute once. The first submission is held
// in flight while the other nine arrive, so they really are replays of a command
// that is still running, and the test still asserts every one of them answers.
// Run under -race this also covers the ledger's locking.
func TestCommandIdempotencyConcurrentReplays(t *testing.T) {
	t.Parallel()
	host := newCommandHost(t)
	submission := contracts.CommandSubmission{CommandID: "c_concurrent", Command: textCommand("racing")}
	gate, started := host.core.hold()
	const replays = 10
	statuses := make([]int, replays)
	failures := make([]error, replays)
	var waiting sync.WaitGroup
	submit := func(index int) {
		statuses[index], _, failures[index] = host.post(submission)
	}
	waiting.Add(1)
	go func() {
		defer waiting.Done()
		submit(0)
	}()
	<-started
	for replay := 1; replay < replays; replay++ {
		waiting.Add(1)
		go func() {
			defer waiting.Done()
			submit(replay)
		}()
	}
	// Give the nine replays time to reach the ledger and wait for the first
	// result, then let the first submission finish.
	time.Sleep(50 * time.Millisecond)
	close(gate)
	host.core.release()
	waiting.Wait()
	accepted := 0
	for replay := range replays {
		if failures[replay] != nil {
			t.Fatalf("submission %d failed: %v", replay, failures[replay])
		}
		switch statuses[replay] {
		case http.StatusAccepted:
			accepted++
		case http.StatusOK:
		default:
			t.Fatalf("submission %d answered %d", replay, statuses[replay])
		}
	}
	if accepted != 1 {
		t.Fatalf("%d submissions were treated as new, want 1", accepted)
	}
	if got := host.core.count(); got != 1 {
		t.Fatalf("the core executed %d commands, want 1", got)
	}
}

// TestCommandReceiptFrameCarriesNoState is the receipt shape: a command.applied
// frame with the id and the outcome, no cursor, no snapshot and no patch.
func TestCommandReceiptFrameCarriesNoState(t *testing.T) {
	host := newCommandHost(t)
	frames := host.openStream(t)
	if initial := nextFrame(t, frames).event(t); initial.Kind != "snapshot" {
		t.Fatalf("the stream opened with %q, want the initial snapshot", initial.Kind)
	}
	if status, body := host.submit(t, contracts.CommandSubmission{CommandID: "c_receipt", Command: textCommand("hello")}); status != http.StatusAccepted {
		t.Fatalf("submission = %d %+v", status, body)
	}
	frame := nextFrame(t, frames)
	if nosniff := frame.header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("the stream skipped the authorize gate: X-Content-Type-Options = %q", nosniff)
	}
	if protocol := frame.header.Get(ProtocolHeader); protocol != strconv.Itoa(contracts.RemoteProtocolVersion) {
		t.Fatalf("the stream skipped the protocol header gate: %q", protocol)
	}
	if frame.id != "" {
		t.Fatalf("the receipt frame advanced the resume cursor to %q", frame.id)
	}
	// A receipt says nothing about the state, so it must not be big enough to
	// smuggle one, and it must name no state section.
	if len(frame.data) > 512 {
		t.Fatalf("the receipt frame is %d B, want a state-free frame under 512 B: %s", len(frame.data), frame.data)
	}
	if bytes.Contains(frame.data, []byte(`"snapshot"`)) || bytes.Contains(frame.data, []byte(`"patch"`)) {
		t.Fatalf("the receipt frame carries state: %s", frame.data)
	}
	receipt := frame.event(t)
	if receipt.Kind != contracts.CommandAppliedKind || receipt.CommandID != "c_receipt" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.OK == nil || !*receipt.OK || receipt.Error != "" {
		t.Fatalf("a successful receipt = %+v", receipt)
	}
	if receipt.Snapshot != nil || receipt.Patch != nil {
		t.Fatal("a receipt frame carried a snapshot or a patch")
	}
}

// TestCommandReceiptReportsFailure is the other receipt shape: a refused command
// still gets a receipt, with ok=false and the error text.
func TestCommandReceiptReportsFailure(t *testing.T) {
	host := newCommandHost(t)
	host.core.fail(errors.New("rename rejected"))
	frames := host.openStream(t)
	nextFrame(t, frames)
	status, body := host.submit(t, contracts.CommandSubmission{CommandID: "c_failed", Command: textCommand("boom")})
	if status != http.StatusBadRequest || body["ok"] != false || body["error"] != "rename rejected" {
		t.Fatalf("a failing submission = %d %+v", status, body)
	}
	receipt := nextFrame(t, frames).event(t)
	if receipt.Kind != contracts.CommandAppliedKind || receipt.CommandID != "c_failed" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.OK == nil || *receipt.OK || receipt.Error != "rename rejected" {
		t.Fatalf("a failing receipt = %+v", receipt)
	}
}

// TestCommandReceiptScopeFiltering is the delivery rule: a receipt goes to the
// subscriptions whose session scope owns the command, and a command that belongs
// to no session goes to every subscriber.
func TestCommandReceiptScopeFiltering(t *testing.T) {
	host := newCommandHost(t)
	ownerStream := host.openStream(t, "s-owner")
	otherStream := host.openStream(t, "s-other")
	nextFrame(t, ownerStream)
	nextFrame(t, otherStream)
	owned := contracts.CommandSubmission{
		CommandID: "c_owned",
		Command:   contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: "s-owner", Text: "scoped", RequestID: "r1"}},
	}
	if status, body := host.submit(t, owned); status != http.StatusAccepted {
		t.Fatalf("scoped submission = %d %+v", status, body)
	}
	if receipt := nextFrame(t, ownerStream).event(t); receipt.CommandID != "c_owned" || receipt.SessionID != "s-owner" {
		t.Fatalf("the owning subscription received %+v", receipt)
	}
	expectNoFrame(t, otherStream, "a subscription scoped to another session")

	// group.create belongs to no session, so every subscriber sees its
	// receipt: no subscription is a better owner of a host-wide command.
	hostWide := contracts.CommandSubmission{CommandID: "c_global", Command: contracts.Command{Kind: "group.create", Text: "shared"}}
	if status, body := host.submit(t, hostWide); status != http.StatusAccepted {
		t.Fatalf("host-wide submission = %d %+v", status, body)
	}
	if receipt := nextFrame(t, ownerStream).event(t); receipt.CommandID != "c_global" || receipt.SessionID != "" {
		t.Fatalf("the owning subscription received %+v for a host-wide command", receipt)
	}
	if receipt := nextFrame(t, otherStream).event(t); receipt.CommandID != "c_global" {
		t.Fatalf("the other subscription received %+v for a host-wide command", receipt)
	}
}

// TestCommandIdempotencyClientPath keeps the bundled client honest: it always
// states an id, so the host accepts its submissions, and re-issuing the same id
// executes once.
func TestCommandIdempotencyClientPath(t *testing.T) {
	host := newCommandHost(t)
	command := textCommand("via client")
	if err := host.client.ExecuteWithID(t.Context(), "c_client", command); err != nil {
		t.Fatal(err)
	}
	if err := host.client.ExecuteWithID(t.Context(), "c_client", command); err != nil {
		t.Fatal(err)
	}
	if got := host.core.count(); got != 1 {
		t.Fatalf("the core executed %d commands for one client id, want 1", got)
	}
	// Execute mints a fresh id per call, which is the right choice for a caller
	// that means "submit once" rather than "retry the same submission".
	if err := host.client.Execute(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	if got := host.core.count(); got != 2 {
		t.Fatalf("the core executed %d commands, want 2", got)
	}
}

func TestCommandIdempotencyClientReplayFailureRemainsAnError(t *testing.T) {
	host := newCommandHost(t)
	host.core.fail(errors.New("rename rejected"))
	command := textCommand("via client failure")
	if err := host.client.ExecuteWithID(t.Context(), "c_client_failure", command); err == nil || !strings.Contains(err.Error(), "rename rejected") {
		t.Fatalf("first failed command = %v, want the core error", err)
	}
	if err := host.client.ExecuteWithID(t.Context(), "c_client_failure", command); err == nil || !strings.Contains(err.Error(), "rename rejected") {
		t.Fatalf("replayed failed command = %v, want the saved core error", err)
	}
	if got := host.core.count(); got != 1 {
		t.Fatalf("the core executed %d failed commands, want 1", got)
	}
}

func TestCommandIdempotencyClientAcceptsLongReplayReceipt(t *testing.T) {
	host := newCommandHost(t)
	commandID := strings.Repeat("long-command-id-", 1024)
	command := textCommand("long client id")
	if err := host.client.ExecuteWithID(t.Context(), commandID, command); err != nil {
		t.Fatalf("first long-id command = %v", err)
	}
	if err := host.client.ExecuteWithID(t.Context(), commandID, command); err != nil {
		t.Fatalf("replayed long-id command = %v", err)
	}
	if err := host.client.ExecuteWithID(t.Context(), commandID+"2", command); err != nil {
		t.Fatalf("distinct long-id command = %v", err)
	}
	if got := host.core.count(); got != 2 {
		t.Fatalf("the core executed %d long-id commands, want 2 distinct IDs", got)
	}
}

// TestCommandIdempotencyBudgetMatchesGates keeps the two numbers the ledger hardcodes in
// step with the machine-readable budget the gate file publishes.
func TestCommandIdempotencyBudgetMatchesGates(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "remote-protocol-v2-gates.json"))
	if err != nil {
		t.Fatal(err)
	}
	var gates struct {
		Budgets struct {
			IdempotencyEntries int `json:"idempotencyEntries"`
			IdempotencySeconds int `json:"idempotencySeconds"`
		} `json:"budgets"`
	}
	if err := json.Unmarshal(data, &gates); err != nil {
		t.Fatal(err)
	}
	if gates.Budgets.IdempotencyEntries != idempotencyEntries {
		t.Fatalf("the ledger keeps %d entries, the budget says %d", idempotencyEntries, gates.Budgets.IdempotencyEntries)
	}
	if seconds := int(idempotencyTTL / time.Second); seconds != gates.Budgets.IdempotencySeconds {
		t.Fatalf("the ledger keeps rows for %d s, the budget says %d", seconds, gates.Budgets.IdempotencySeconds)
	}
}
