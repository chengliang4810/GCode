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
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"sync/atomic"
)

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

type commandHost struct {
	server *httptest.Server
	client *Client
	core   *gcodehost.Host
	ledger *idempotencyLedger
	clock  *testClock
	token  string
}

func newCommandHost(t *testing.T) *commandHost {
	t.Helper()
	core := revisionEngine(t, t.TempDir())
	clock := &testClock{now: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)}
	devices, token := testPairedDevices(t, hostauth.Control)
	return startCommandHost(t, Server{Core: core, Devices: devices, Now: clock.Now}, core, clock, token)
}

func startCommandHost(t *testing.T, config Server, core *gcodehost.Host, clock *testClock, token string) *commandHost {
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
	return &commandHost{server: server, client: client, core: core, clock: clock, token: token, ledger: config.Devices.ledger}
}

func textCommand(text string) contracts.CreateGroup { return contracts.CreateGroup{Text: text} }
func groupCount(t *testing.T, core *gcodehost.Host) int {
	t.Helper()
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(state.SessionGroups)
}

func setupCommandProvider(t *testing.T, core *gcodehost.Host, question bool) {
	t.Helper()
	var asked atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if question && asked.CompareAndSwap(false, true) {
			args := `{"questions":[{"question":"Continue?","header":"Choice","options":[{"label":"Allow","description":"Continue the task"},{"label":"Deny","description":"Stop the task"}]}]}`
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"ask","type":"function","function":{"name":"request_user_input","arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", args)
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(provider.Close)
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.General.ThreadNamingModel = "first-message"
	if err = core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	config := model.Provider{ID: "test", Name: "Test", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "model"}}}
	providers, err := core.ProviderConfigurations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var version uint64
	for _, existing := range providers {
		if existing.Provider.ID == config.ID {
			version = contracts.ProviderConfigurationVersion(existing.Provider, existing.HasAPIKey)
		}
	}
	if err = core.SaveProvider(t.Context(), contracts.SaveProvider{Version: version, Provider: &contracts.ProviderInput{Provider: config}}); err != nil {
		t.Fatal(err)
	}
}

func TestCommandEnvelopeRejectedBeforeDispatch(t *testing.T) {
	host := newCommandHost(t)

	for _, kind := range []string{"settings.update", "storage.change", "background.remove", "provider.save", "resource.mcp.save", "automation.save", "device.rename", "future.action"} {
		body := fmt.Sprintf(`{"commandId":"forbidden","command":{"kind":%q}}`, kind)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, host.server.URL+"/v1/commands", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := host.client.sendAcceptingStatus(req, http.StatusForbidden)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("control cannot submit %s: %d", kind, resp.StatusCode)
		}
	}
	for _, suffix := range []string{"{}", "null", "x", strings.Repeat(" ", maxCommandBytes)} {
		body := `{"commandId":"one","command":{"kind":"group.create","text":"updated"}}` + suffix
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
	if n := groupCount(t, host.core); n != 0 {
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
	if err := client.SubmitWithID(t.Context(), "original", textCommand("updated")); err == nil {
		t.Fatal("command accepted a receipt for another submission")
	}
}

// doPost submits one command submission over the real handler and leaves the
// response open so tests can inspect headers as well as the JSON body.
func (h *commandHost) doPost(submission commandSubmission) (*http.Response, error) {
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
	request.Header.Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
	return h.server.Client().Do(request)
}

// post submits one command submission over the real handler: device token,
// protocol header and control scope are all part of the behaviour under test.
func (h *commandHost) post(submission commandSubmission) (int, map[string]any, error) {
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
func (h *commandHost) submit(t *testing.T, submission commandSubmission) (int, map[string]any) {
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
	request.Header.Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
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
		initial := true
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "id: "):
				id = strings.TrimPrefix(line, "id: ")
			case strings.HasPrefix(line, "data: "):

				data := []byte(strings.TrimPrefix(line, "data: "))
				var frame struct{ Kind string }
				if initial || json.Unmarshal(data, &frame) != nil || frame.Kind == string(contracts.EventCommandApplied) {
					frames <- sseFrame{id: id, data: data, header: response.Header}
					initial = false
				}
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
	submission := commandSubmission{CommandID: "c_replay", Operation: textCommand("first")}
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
	if got := groupCount(t, host.core); got != 1 {
		t.Fatalf("the core executed %d commands, want 1", got)
	}
}

func TestRemoteQuestionActionsRequireControlAndCurrentPrompt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	h, id, q := startRemoteQuestion(t, ctx)
	readers, token := testPairedDevices(t, hostauth.Read)
	viewer := startCommandHost(t, Server{Core: h.core, Devices: readers, Now: h.clock.Now}, h.core, h.clock, token).client
	for client, scope := range map[*Client]hostauth.Scope{viewer: hostauth.Read, h.client: hostauth.Control} {
		_, err := client.Subscribe(ctx, id)
		if err != nil || client.DeviceScope() != scope {
			t.Fatalf("scope %s, want %s: %v", client.DeviceScope(), scope, err)
		}
	}
	s, err := viewer.Snapshot(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	stop := contracts.StopMessage{SessionID: id, RunID: contracts.ActiveRunID(s, id), QuestionID: q}
	answer := contracts.AnswerQuestion{SessionID: id, ID: q, QuestionAnswers: []contracts.QuestionAnswer{{Options: []string{"Allow"}}}}
	for _, op := range []contracts.Operation{stop, answer} {
		if err := op.Apply(ctx, viewer); !errors.Is(err, ErrScope) {
			t.Fatalf("viewer %T: %v", op, err)
		}
	}
	stale := stop
	stale.QuestionID = "previous"
	for range 2 {
		if err := h.client.SubmitWithID(ctx, "wrong-question", stale); !errors.Is(err, contracts.ErrQuestionClosed) {
			t.Fatalf("wrong question stop: %v", err)
		}
	}
	if err := h.client.SubmitWithID(ctx, "wrong-question", stop); !errors.Is(err, errCommandIDConflict) {
		t.Fatalf("changed target reused command ID: %v", err)
	}
	if err := h.client.AnswerQuestion(ctx, answer); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteQuestionAnswerReachesCoreOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	host, sessionID, questionID := startRemoteQuestion(t, ctx)
	submission := commandSubmission{CommandID: "c_question_answer", Operation: contracts.AnswerQuestion{
		SessionID: sessionID, ID: questionID, QuestionAnswers: []contracts.QuestionAnswer{{Options: []string{"Deny"}}},
	}}
	for _, want := range []int{http.StatusAccepted, http.StatusOK} {
		if got, body := host.submit(t, submission); got != want || body["ok"] != true {
			t.Fatalf("submit answer: %d %+v", got, body)
		}
	}
	for range 2 {
		if err := host.client.SubmitWithID(ctx, "c_duplicate_answer", submission.Operation); !errors.Is(err, contracts.ErrQuestionClosed) {
			t.Fatalf("resubmitting a closed question: %v", err)
		}
	}
	state, err := host.core.Snapshot(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, message := range state.Messages[sessionID] {
		for _, block := range message.Blocks {
			q := block.Question
			if q == nil || q.ID != questionID {
				continue
			}
			if !q.Resolved || len(q.Answers) != 1 || len(q.Answers[0].Options) != 1 || q.Answers[0].Options[0] != "Deny" {
				t.Fatalf("persisted question: %+v", q)
			}
			found++
		}
	}
	if found != 1 {
		t.Fatalf("answered questions: %d", found)
	}

}

func TestCommandMessageRetriesUseTheSendRequestID(t *testing.T) {
	host := newCommandHost(t)
	setupCommandProvider(t, host.core, false)
	cmd := contracts.SendMessage{ModelID: "test/model", Text: "message", RequestID: "one-send"}
	for range 2 {
		if err := host.client.SendMessage(t.Context(), cmd); err != nil {
			t.Fatal(err)
		}
	}
	cmd.Text = "different"
	if err := host.client.SendMessage(t.Context(), cmd); err == nil {
		t.Fatal("request id accepted conflicting text")
	}
	state, err := host.core.Snapshot(t.Context())
	if err != nil || len(state.Runs) != 1 || state.Runs[0].RequestID != cmd.RequestID {
		t.Fatalf("runs: %+v, err=%v", state.Runs, err)
	}
}

func TestCommandIdempotencySurvivesHostRestart(t *testing.T) {
	core := revisionEngine(t, t.TempDir())
	clock := &testClock{now: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)}
	devices, token := testPairedDevices(t, hostauth.Control)
	config := Server{Core: core, Devices: devices, Now: clock.Now}
	submission := commandSubmission{CommandID: "c_restart", Operation: textCommand("rename")}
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
	submission.Operation = textCommand("different")
	if status, _ := host.submit(t, submission); status != http.StatusConflict {
		t.Fatalf("changed submission = %d", status)
	}
	if got := groupCount(t, core); got != 1 {
		t.Fatalf("core executed %d commands across two listeners, want 1", got)
	}
}

// TestCommandIdempotencyRequiresCommandID is the rule that there is no silent
// exemption: a submission without an id is refused instead of running unguarded.
func TestCommandIdempotencyRequiresCommandID(t *testing.T) {
	host := newCommandHost(t)
	status, body := host.submit(t, commandSubmission{Operation: textCommand("no id")})
	if status != http.StatusBadRequest || body["error"] != errCommandIDRequired.Error() {
		t.Fatalf("a submission without commandId = %d %+v", status, body)
	}
	if got := groupCount(t, host.core); got != 0 {
		t.Fatalf("the core executed %d commands for an id-less submission", got)
	}
}

// TestCommandIdempotencyRejectsConflictingBody is the other half of the key:
// the id names one submission, so reusing it for a different body is a conflict
// and runs nothing.
func TestCommandIdempotencyRejectsConflictingBody(t *testing.T) {
	host := newCommandHost(t)
	first := commandSubmission{CommandID: "c_conflict", Operation: textCommand("first")}
	if status, body := host.submit(t, first); status != http.StatusAccepted {
		t.Fatalf("first submission = %d %+v", status, body)
	}
	status, body := host.submit(t, commandSubmission{CommandID: "c_conflict", Operation: textCommand("second")})
	if status != http.StatusConflict || body["error"] != errCommandIDConflict.Error() {
		t.Fatalf("a conflicting body = %d %+v", status, body)
	}
	if got := groupCount(t, host.core); got != 1 {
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
	submission := commandSubmission{CommandID: "c_ttl", Operation: textCommand("expiring")}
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
	if got := groupCount(t, host.core); got != 2 {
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
	oldest := commandSubmission{CommandID: "c_oldest", Operation: textCommand("oldest")}
	if status, body := host.submit(t, oldest); status != http.StatusAccepted {
		t.Fatalf("the oldest submission = %d %+v", status, body)
	}
	for i := range idempotencyEntries {
		id := fmt.Sprintf("c_filler_%03d", i)
		if first, _, err := host.ledger.begin(t.Context(), id, [32]byte{1}); err != nil || !first {
			t.Fatalf("filler %d: first=%t, err=%v", i, first, err)
		}
		if result := host.ledger.finish(id, idempotencyOutcome{status: claimAccepted}); result.status != claimAccepted {
			t.Fatalf("filler %d: %+v", i, result)
		}
	}
	// The ledger holds 256 rows and the oldest one just fell out of it.
	status, body := host.submit(t, oldest)
	if status != http.StatusAccepted || body["replayed"] != nil {
		t.Fatalf("an evicted id = %d %+v, want a fresh execution", status, body)
	}
	if got := groupCount(t, host.core); got != 2 {
		t.Fatalf("the core executed %d commands, want 2", got)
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
	var oldest string
	for index := 0; index < idempotencyEntries; index++ {
		id := fmt.Sprintf("in-flight-%03d", index)
		first, _, err := ledger.begin(context.Background(), id, digest)
		if err != nil || !first {
			t.Fatalf("begin %q = first=%t err=%v, want a new row", id, first, err)
		}
		if index == 0 {
			oldest = id
		}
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
	ledger.finish(oldest, idempotencyOutcome{status: claimAccepted})
	first, _, err := ledger.begin(context.Background(), "overflow", digest)
	if err != nil || !first {
		t.Fatalf("overflow after one settle = first=%t err=%v, want a new row", first, err)
	}
}

// TestCommandIdempotencyHTTPRefusesAnOverfullLedger exercises the public
// handler, including the retry hint a mobile client needs when every retained
// command is still executing.
func TestCommandIdempotencyHTTPRefusesAnOverfullLedger(t *testing.T) {
	host := newCommandHost(t)

	for index := range idempotencyEntries {
		id := fmt.Sprintf("http-full-%03d", index)
		digest, err := commandDigest(textCommand(id))
		if err != nil {
			t.Fatal(err)
		}
		if fresh, _, err := host.ledger.begin(t.Context(), id, digest); err != nil || !fresh {
			t.Fatalf("reserve %d: %v", index, err)
		}
	}
	response, err := host.doPost(commandSubmission{CommandID: "http-overflow", Operation: textCommand("overflow")})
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

	if got := groupCount(t, host.core); got != 0 {
		t.Fatalf("overflow changed %d groups", got)
	}
}

func TestCommandIdempotencyConcurrentReplays(t *testing.T) {
	t.Parallel()
	host := newCommandHost(t)
	submission := commandSubmission{CommandID: "c_concurrent", Operation: textCommand("racing")}

	const replays = 10
	statuses := make([]int, replays)
	failures := make([]error, replays)
	start := make(chan struct{})
	var waiting sync.WaitGroup
	for replay := range replays {
		waiting.Go(func() {
			<-start
			statuses[replay], _, failures[replay] = host.post(submission)
		})
	}
	close(start)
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
	if got := groupCount(t, host.core); got != 1 {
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
	if status, body := host.submit(t, commandSubmission{CommandID: "c_receipt", Operation: textCommand("hello")}); status != http.StatusAccepted {
		t.Fatalf("submission = %d %+v", status, body)
	}
	frame := nextFrame(t, frames)
	if nosniff := frame.header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("the stream skipped the authorize gate: X-Content-Type-Options = %q", nosniff)
	}
	if protocol := frame.header.Get(ProtocolHeader); protocol != strconv.Itoa(ProtocolVersion) {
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
	if receipt.Kind != contracts.EventCommandApplied || receipt.CommandID != "c_receipt" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.OK == nil || !*receipt.OK || receipt.Error != "" {
		t.Fatalf("a successful receipt = %+v", receipt)
	}
	if receipt.Snapshot != nil || receipt.Update != nil {
		t.Fatal("a receipt frame carried a snapshot or a patch")
	}
}

// TestCommandReceiptReportsFailure is the other receipt shape: a refused command
// still gets a receipt, with ok=false and the error text.
func TestCommandReceiptReportsFailure(t *testing.T) {
	host := newCommandHost(t)

	frames := host.openStream(t)
	nextFrame(t, frames)
	status, body := host.submit(t, commandSubmission{CommandID: "c_failed", Operation: textCommand("")})
	if status != http.StatusBadRequest || body["ok"] != false || body["error"] != "group title is required" {
		t.Fatalf("a failing submission = %d %+v", status, body)
	}
	receipt := nextFrame(t, frames).event(t)
	if receipt.Kind != contracts.EventCommandApplied || receipt.CommandID != "c_failed" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.OK == nil || *receipt.OK || receipt.Error != "group title is required" {
		t.Fatalf("a failing receipt = %+v", receipt)
	}
}

// TestCommandReceiptScopeFiltering is the delivery rule: a receipt goes to the
// subscriptions whose session scope owns the command, and a command that belongs
// to no session goes to every subscriber.
func TestCommandReceiptScopeFiltering(t *testing.T) {
	host := newCommandHost(t)

	for _, name := range []string{"owner", "other"} {
		if err := host.core.CreateSession(t.Context(), contracts.CreateSession{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	state, err := host.core.Snapshot(t.Context())
	if err != nil || len(state.Sessions) != 2 {
		t.Fatalf("sessions=%d err=%v", len(state.Sessions), err)
	}
	ownerID := state.Sessions[0].ID
	ownerStream := host.openStream(t, ownerID)
	otherStream := host.openStream(t, state.Sessions[1].ID)
	nextFrame(t, ownerStream)
	nextFrame(t, otherStream)
	owned := commandSubmission{CommandID: "c_owned", Operation: contracts.ArchiveSession{ID: ownerID, Enabled: true}}
	if status, body := host.submit(t, owned); status != http.StatusAccepted {
		t.Fatalf("scoped submission = %d %+v", status, body)
	}
	if receipt := nextFrame(t, ownerStream).event(t); receipt.CommandID != "c_owned" || receipt.SessionID != ownerID {
		t.Fatalf("the owning subscription received %+v", receipt)
	}
	expectNoFrame(t, otherStream, "a subscription scoped to another session")

	// group.create belongs to no session, so every subscriber sees its
	// receipt: no subscription is a better owner of a host-wide command.
	hostWide := commandSubmission{CommandID: "c_global", Operation: contracts.CreateGroup{Text: "shared"}}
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
	if err := host.client.SubmitWithID(t.Context(), "c_client", command); err != nil {
		t.Fatal(err)
	}
	if err := host.client.SubmitWithID(t.Context(), "c_client", command); err != nil {
		t.Fatal(err)
	}
	if got := groupCount(t, host.core); got != 1 {
		t.Fatalf("the core executed %d commands for one client id, want 1", got)
	}
	if err := host.client.CreateGroup(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	if got := groupCount(t, host.core); got != 2 {
		t.Fatalf("the core executed %d commands, want 2", got)
	}
}

func TestCommandIdempotencyClientReplayFailureRemainsAnError(t *testing.T) {
	host := newCommandHost(t)

	command := textCommand("")
	if err := host.client.SubmitWithID(t.Context(), "c_client_failure", command); err == nil || !strings.Contains(err.Error(), "group title is required") {
		t.Fatalf("first failed command = %v, want the core error", err)
	}
	if err := host.client.SubmitWithID(t.Context(), "c_client_failure", command); err == nil || !strings.Contains(err.Error(), "group title is required") {
		t.Fatalf("replayed failed command = %v, want the saved core error", err)
	}
	if got := groupCount(t, host.core); got != 0 {
		t.Fatalf("failed write created %d groups", got)
	}
}

func TestCommandIdempotencyClientAcceptsLongReplayReceipt(t *testing.T) {
	host := newCommandHost(t)
	commandID := strings.Repeat("long-command-id-", 1024)
	command := textCommand("long client id")
	if err := host.client.SubmitWithID(t.Context(), commandID, command); err != nil {
		t.Fatalf("first long-id command = %v", err)
	}
	if err := host.client.SubmitWithID(t.Context(), commandID, command); err != nil {
		t.Fatalf("replayed long-id command = %v", err)
	}
	if err := host.client.SubmitWithID(t.Context(), commandID+"2", command); err != nil {
		t.Fatalf("distinct long-id command = %v", err)
	}
	if got := groupCount(t, host.core); got != 2 {
		t.Fatalf("the core executed %d long-id commands, want 2 distinct IDs", got)
	}
}

// TestCommandIdempotencyBudgetMatchesGates keeps the two numbers the ledger hardcodes in
// step with the machine-readable budget the gate file publishes.
func TestCommandIdempotencyBudgetMatchesGates(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "remote-protocol-gates.json"))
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

func startRemoteQuestion(t *testing.T, ctx context.Context) (*commandHost, string, string) {
	t.Helper()
	host := newCommandHost(t)
	setupCommandProvider(t, host.core, true)
	events, err := host.core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = host.client.SendMessage(ctx, contracts.SendMessage{ModelID: "test/model", Text: "Ask me", RequestID: "ask"}); err != nil {
		t.Fatal(err)
	}
	var sessionID, questionID string
	for questionID == "" {
		select {
		case <-ctx.Done():
			t.Fatal("question did not arrive")
		case event, ok := <-events:
			if !ok {
				t.Fatal("event stream closed")
			}
			if event.Kind != "input.requested" {
				continue
			}
			sessionID = event.SessionID
			state, err := host.core.Snapshot(ctx, sessionID)
			if err != nil {
				t.Fatal(err)
			}
			for _, message := range state.Messages[sessionID] {
				for _, block := range message.Blocks {
					if block.Question != nil {
						questionID = block.Question.ID
					}
				}
			}
		}
	}

	return host, sessionID, questionID
}

func TestRemoteQueuedEditAndSteering(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	host, sessionID, _ := startRemoteQuestion(t, ctx)
	next := contracts.SendMessage{SessionID: sessionID, ModelID: "test/model", Text: "Initial follow-up", RequestID: "follow-up"}
	if err := host.client.SendMessage(ctx, next); err != nil {
		t.Fatal(err)
	}
	read := func() contracts.QueuedMessage {
		t.Helper()
		state, err := host.core.Snapshot(ctx, sessionID)
		if err != nil || len(state.Queue) != 1 {
			t.Fatalf("queued follow-up: %v %v", state.Queue, err)
		}
		return state.Queue[0]
	}
	row := read()
	edit := contracts.EditQueuedMessage{ID: row.ID, SessionID: sessionID, ExpectedText: &row.Text, Text: "Updated follow-up"}
	missing := edit
	missing.ExpectedText = nil
	if status, _ := host.submit(t, commandSubmission{CommandID: "no-original", Operation: missing}); status != http.StatusBadRequest {
		t.Fatalf("edit without original text returned HTTP %d", status)
	}
	for range 2 {
		if err := host.client.SubmitWithID(ctx, "edit-once", edit); err != nil {
			t.Fatal(err)
		}
	}
	changed := edit
	changed.Text = "Conflicting follow-up"
	if err := host.client.SubmitWithID(ctx, "edit-once", changed); err == nil {
		t.Fatal("same operation ID accepted a different edit")
	}
	status, reply := host.submit(t, commandSubmission{CommandID: "stale-edit", Operation: changed})
	if status != http.StatusConflict || reply["error"] != queueChangedCode {
		t.Fatalf("stale queue edit: status=%d reply=%v, current text=%q", status, reply, read().Text)
	}
	if err := host.client.SubmitWithID(ctx, "stale-edit", changed); !errors.Is(err, contracts.ErrQueueChanged) {
		t.Fatalf("replayed stale edit: %v", err)
	}
	if err := host.client.EditQueuedMessage(ctx, changed); !errors.Is(err, contracts.ErrQueueChanged) {
		t.Fatalf("new stale edit: %v", err)
	}
	state, err := host.client.Snapshot(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.client.SteerQueuedMessage(ctx, contracts.SteerQueuedMessage{ID: row.ID, SessionID: sessionID, RunID: contracts.ActiveRunID(state, sessionID)}); err != nil {
		t.Fatal(err)
	}
	changed.ExpectedText = &edit.Text
	if err := host.client.EditQueuedMessage(ctx, changed); err == nil {
		t.Fatal("an active steering message remained editable")
	}
	if got := read(); got.ID != row.ID || got.SessionID != sessionID || !got.Steering() || got.Text != edit.Text {
		t.Fatalf("unexpected steering message: %+v", got)
	}
}

func TestRunChangedReceiptsDoNotRetargetCommands(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	h, id, _ := startRemoteQuestion(t, ctx)
	snapshot := func() contracts.Snapshot {
		t.Helper()
		state, err := h.client.Snapshot(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	first := contracts.ActiveRunID(snapshot(), id)
	if first == "" {
		t.Fatal("missing active run while waiting for input")
	}
	events, err := h.core.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	waitFor := func(kind contracts.EventKind) {
		t.Helper()
		for {
			select {
			case ev, ok := <-events:
				if !ok {
					t.Fatal("event stream closed")
				}
				if ev.SessionID == id && ev.Kind == kind {
					return
				}
			case <-ctx.Done():
				t.Fatalf("waiting for %s: %v", kind, ctx.Err())
			}
		}
	}
	stop := contracts.StopMessage{SessionID: id, RunID: first}
	if err := h.client.StopMessage(ctx, stop); err != nil {
		t.Fatal(err)
	}
	waitFor(contracts.EventRunFinished)
	if contracts.RetryableRunID(snapshot(), id) != first {
		t.Fatal("stopped run is not resumable")
	}
	setupCommandProvider(t, h.core, true)
	if err := h.client.SendMessage(ctx, contracts.SendMessage{SessionID: id, Text: "Ask again", RequestID: "second"}); err != nil {
		t.Fatal(err)
	}
	waitFor(contracts.EventInputRequested)
	second := contracts.ActiveRunID(snapshot(), id)
	if second == "" || second == first {
		t.Fatal("missing second run")
	}
	if err := h.client.SendMessage(ctx, contracts.SendMessage{SessionID: id, RunID: second, Text: "Later", Delivery: contracts.DeliveryFollowUp, RequestID: "queued"}); err != nil {
		t.Fatal(err)
	}
	state := snapshot()
	if len(state.Queue) != 1 {
		t.Fatalf("queue=%d", len(state.Queue))
	}
	row := state.Queue[0].ID
	retry := contracts.RetryMessage{SessionID: id, RunID: first}
	steer := contracts.SendMessage{SessionID: id, RunID: first, Delivery: contracts.DeliverySteer, Text: "Only for first", RequestID: "steer"}
	for i, cmd := range []contracts.Operation{
		stop, retry, steer,
		contracts.SendMessage{SessionID: id, RunID: first, Delivery: contracts.DeliveryFollowUp, Text: "Only after first", RequestID: "follow-up"},
		contracts.SteerQueuedMessage{SessionID: id, ID: row, RunID: first},
		contracts.RunQueuedMessage{SessionID: id, ID: row},
	} {
		for range 2 {
			err := h.client.SubmitWithID(ctx, fmt.Sprintf("expired-%d", i), cmd)
			if !errors.Is(err, contracts.ErrRunChanged) {
				t.Fatalf("%T returned %v", cmd, err)
			}
			var rejected *SendRejected
			if _, sending := cmd.(contracts.SendMessage); sending && !errors.As(err, &rejected) {
				t.Fatal("a refused send was treated as unconfirmed")
			}
		}
	}
	state = snapshot()
	if contracts.ActiveRunID(state, id) != second || len(state.Queue) != 1 || state.Queue[0].ID != row || state.Queue[0].Steering() {
		t.Fatal("a stale command changed the new run or its follow-up")
	}
	if err := h.client.RemoveQueuedMessage(ctx, contracts.RemoveQueuedMessage{SessionID: id, ID: row}); err != nil {
		t.Fatal(err)
	}
	if err := h.client.StopMessage(ctx, contracts.StopMessage{SessionID: id, RunID: second}); err != nil {
		t.Fatal(err)
	}
	waitFor(contracts.EventRunFinished)
	if err := h.client.RetryMessage(ctx, retry); !errors.Is(err, contracts.ErrRunChanged) {
		t.Fatalf("retried the wrong interruption: %v", err)
	}
	if err := h.client.RetryMessage(ctx, contracts.RetryMessage{SessionID: id, RunID: second}); err != nil {
		t.Fatal(err)
	}
	waitFor(contracts.EventRunFinished)
	if err := h.client.SendMessage(ctx, steer); !errors.Is(err, contracts.ErrRunChanged) {
		t.Fatalf("late steering: %v", err)
	}
	if err := h.client.RetryMessage(ctx, retry); !errors.Is(err, contracts.ErrRunChanged) {
		t.Fatalf("retried after success: %v", err)
	}
	state = snapshot()
	if len(state.Runs) != 3 || state.Runs[2].Status != contracts.RunStatusCompleted || len(state.Queue) != 0 {
		t.Fatalf("unexpected runs after retry: %+v", state.Runs)
	}
}

func TestRemotePausedQueueRequiresAnExplicitRelease(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	h, id, question := startRemoteQuestion(t, ctx)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() contracts.Snapshot {
		t.Helper()
		state, err := h.client.Snapshot(ctx, id)
		check(err)
		return state
	}
	events, err := h.core.Subscribe(ctx, id)
	check(err)
	finish := func() contracts.Snapshot {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatal("execution did not finish")
			case event, ok := <-events:
				if !ok {
					t.Fatal("event stream closed")
				}
				if event.Kind == contracts.EventRunFinished && event.SessionID == id {
					return snapshot()
				}
			}
		}
	}
	for _, text := range []string{"B", "C"} {
		check(h.client.SendMessage(ctx, contracts.SendMessage{SessionID: id, RunID: contracts.ActiveRunID(snapshot(), id), RequestID: text, Text: text, Delivery: contracts.DeliveryFollowUp}))
	}
	stop := contracts.StopMessage{SessionID: id, RunID: contracts.ActiveRunID(snapshot(), id), QuestionID: question}
	for range 2 {
		check(h.client.SubmitWithID(ctx, "stop-at-question", stop))
	}
	answer := contracts.AnswerQuestion{SessionID: id, ID: question, QuestionAnswers: []contracts.QuestionAnswer{{Options: []string{"Allow"}}}}
	if err := h.client.AnswerQuestion(ctx, answer); !errors.Is(err, contracts.ErrQuestionClosed) {
		t.Fatalf("late answer: %v", err)
	}
	state := finish()
	pause := state.Sessions[state.SessionIndex(id)].QueuePauseID
	if len(state.Queue) != 2 || pause == "" {
		t.Fatal("missing paused queue on remote client")
	}
	check(h.client.RunQueuedMessage(ctx, contracts.RunQueuedMessage{SessionID: id, ID: state.Queue[1].ID}))
	state = finish()
	if len(state.Queue) != 1 || state.Queue[0].Text != "B" || state.Sessions[state.SessionIndex(id)].QueuePauseID != pause {
		t.Fatal("one selection drained the remote queue")
	}
	resume := contracts.ResumeQueue{SessionID: id, PauseID: pause}
	check(h.client.SubmitWithID(ctx, "release", resume))
	state = finish()
	if len(state.Queue) != 0 || state.Sessions[state.SessionIndex(id)].QueuePauseID != "" || len(state.Runs) != 3 || state.Runs[1].RequestID != "C" || state.Runs[2].RequestID != "B" {
		t.Fatal("the paired client did not observe the explicit queue release")
	}
	check(h.client.SubmitWithID(ctx, "release", resume))
	for range 2 {
		if err := h.client.SubmitWithID(ctx, "expired", resume); !errors.Is(err, contracts.ErrQueueChanged) {
			t.Fatalf("expired release: %v", err)
		}
	}
	if state := snapshot(); len(state.Runs) != 3 {
		t.Fatal("replayed release triggered extra work")
	}
}
