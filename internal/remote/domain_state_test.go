package remote

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/remote/wire"
	sessions "gcode/internal/session"
	sessionstore "gcode/internal/session/store"
	"gcode/internal/storage"
)

func openSnapshotHost(t *testing.T, state contracts.Snapshot) *gcodehost.Host {
	t.Helper()
	home := t.TempDir()
	roots, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	defer roots.Close()
	journal := sessionstore.New(roots, &state)
	for i := range state.Sessions {
		item := &state.Sessions[i]
		if !sessionstore.ValidSessionDirectoryID(item.ID) {
			t.Fatalf("invalid saved session %q", item.ID)
		}
		item.StorageRootID = roots.ActiveRootID()
		if err := os.MkdirAll(filepath.Join(roots.Directory(), "sessions", item.ID), 0700); err != nil {
			t.Fatal(err)
		}
		journal.Transcripts[item.ID] = &sessions.Transcript{}
		journal.MarkDirty(item.ID)
	}
	journal.StatisticsDirty = true
	if err := journal.Prepare(false, true).Commit(); err != nil {
		t.Fatal(err)
	}
	if err := roots.Close(); err != nil {
		t.Fatal(err)
	}
	core, _ := openStoredHost(t, home)
	return core
}

func testStatus(t *testing.T, core *gcodehost.Host) contracts.HostStatus {
	t.Helper()
	status, err := core.HostStatus(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return status
}

func domainData() contracts.Snapshot {
	return contracts.Snapshot{
		Revision: 903,
		Sessions: []contracts.Session{
			{ID: "session00007", Title: "Selected", Status: contracts.Idle,
				Goal: &contracts.SessionGoal{ID: "g_7", Objective: "keep the goal"}},
			{ID: "session00009", Title: "Other", Status: contracts.Idle,
				Goal: &contracts.SessionGoal{ID: "g_9", Objective: "scoped out"}},
		},
		Messages: map[string][]contracts.Message{
			"session00007": {{ID: "m_7", SessionID: "session00007", Role: "user",
				Blocks: []contracts.Block{{ID: "b_7", Kind: "text", Text: "hello"}}}},
			"session00009": {{ID: "m_9", SessionID: "session00009", Role: "assistant",
				Blocks: []contracts.Block{{ID: "b_9", Kind: "text", Text: "hi"}}}},
		},
	}
}

func domainStatePath(domain contracts.Domain, sessionIDs ...string) string {
	path := "/v1/state/" + string(domain)
	query := make(url.Values)
	for _, id := range sessionIDs {
		query.Add("sessionId", id)
	}
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return path
}

func TestReadConversationMetricsUsesExistingScopedDomain(t *testing.T) {
	data := domainData()
	data.ContextUsage = map[string]contracts.ContextUsage{"session00007": {Sources: []model.ContextSource{{Kind: "tools", Name: "read", Tokens: 20}}}}
	data.Metrics = map[string]contracts.ConversationMetrics{
		"session00007": {Requests: []contracts.RequestReading{{Model: "test", InputKnown: true}}, Turns: map[string]contracts.ExecutionMetrics{"turn": {Totals: contracts.ModelRequestTotals{Input: 120}}}},
		"session00009": {Summary: contracts.ExecutionMetrics{Totals: contracts.ModelRequestTotals{Input: 40}}},
	}
	core := openSnapshotHost(t, data)
	fixture := serveTestHost(t, core)
	host := httptest.NewServer(fixture.handler)
	t.Cleanup(host.Close)
	client, err := NewClient(host.URL, fixture.tokens[hostauth.Read])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	result, err := client.ReadConversationMetrics(t.Context(), "session00007")
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Metrics["session00007"]; len(got.Sources) != 1 || got.Sources[0].Name != "read" || len(got.Requests) != 1 || got.Requests[0].Model != "test" {
		t.Fatalf("remote detail %+v", got)
	}
	if result.Revision != data.Revision || len(result.Metrics) != 1 || result.Metrics["session00007"].Turns["turn"].Totals.Input != 120 {
		t.Fatalf("conversation metrics = %+v", result)
	}
}

func decodeDomainReply(t *testing.T, recorder *httptest.ResponseRecorder) wire.DomainValueReply {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("state read answered %d: %s", recorder.Code, recorder.Body.String())
	}
	var reply wire.DomainValueReply
	if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil {
		t.Fatalf("state read is not a domain value reply: %v (%s)", err, recorder.Body.String())
	}
	return reply
}

func decodeValue(t *testing.T, raw json.RawMessage, empty any) any {
	t.Helper()
	pointer := reflect.New(reflect.TypeOf(empty))
	if err := json.Unmarshal(raw, pointer.Interface()); err != nil {
		t.Fatalf("domain value is not decodable as %T: %v (%s)", empty, err, raw)
	}
	return pointer.Elem().Interface()
}

func TestDomainStateScopeMatrix(t *testing.T) {
	t.Parallel()
	host := serveTestHost(t, openSnapshotHost(t, domainData()))
	for _, scope := range []hostauth.Scope{hostauth.Read, hostauth.Control, hostauth.Admin} {
		if recorder := host.call(scope, http.MethodGet, domainStatePath(contracts.DomainSessions), ""); recorder.Code != http.StatusOK {
			t.Fatalf("a %s device answered %d reading sessions, want 200", scope, recorder.Code)
		}
	}
	if recorder := host.callWith("", http.MethodGet, domainStatePath(contracts.DomainSessions), "", true); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("a request without a device token answered %d, want 401", recorder.Code)
	}
	if recorder := host.callWith(hostauth.Admin, http.MethodGet, domainStatePath(contracts.DomainSessions), "", false); recorder.Code != http.StatusUpgradeRequired {
		t.Fatalf("a request without the protocol header answered %d, want 426", recorder.Code)
	}
	if recorder := host.call(hostauth.Read, http.MethodGet, domainStatePath("not-a-domain"), ""); recorder.Code != http.StatusBadRequest {
		t.Fatalf("an unknown domain answered %d, want 400 (never 404)", recorder.Code)
	}
}

func TestDomainStateUnknownDomainAnswersAcceptList(t *testing.T) {
	t.Parallel()
	host := serveTestHost(t, openSnapshotHost(t, domainData()))
	recorder := host.call(hostauth.Read, http.MethodGet, domainStatePath("not-a-domain"), "")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unknown domain answered %d, want 400", recorder.Code)
	}
	var body DomainError
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("unknown-domain body is not JSON: %v (%s)", err, recorder.Body.String())
	}
	if body.Error != "unknown-domain" {
		t.Fatalf("unknown-domain body states %q", body.Error)
	}
	if got := body.Accept; !slices.Equal(got, wire.DomainNames()) {
		t.Fatalf("accept = %v, want DomainNames() %v", got, wire.DomainNames())
	}
	if len(body.Accept) != len(contracts.AllDomains) {
		t.Fatalf("accept lists %d domains, AllDomains has %d", len(body.Accept), len(contracts.AllDomains))
	}
	if body.Message == "" {
		t.Fatal("an unknown-domain refusal carries no message")
	}
	for _, name := range body.Accept {
		if recorder := host.call(hostauth.Read, http.MethodGet, domainStatePath(contracts.Domain(name)), ""); recorder.Code != http.StatusOK {
			t.Fatalf("accept names %q but reading it answered %d: %s", name, recorder.Code, recorder.Body.String())
		}
	}
}

func TestDomainStateValueMatchesSnapshot(t *testing.T) {
	t.Parallel()
	core := openSnapshotHost(t, domainData())
	host := serveTestHost(t, core)
	provider := model.Provider{ID: "reading", Name: "Reading", Protocol: model.Chat, BaseURL: "https://example.invalid", Models: []model.Model{{ID: "reader"}}}
	if err := core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		domain   contracts.Domain
		sessions []string
		empty    any
		field    func(contracts.Snapshot) any
	}{
		{contracts.DomainSessions, nil, []contracts.Session(nil),
			func(snapshot contracts.Snapshot) any { return snapshot.Sessions }},
		{contracts.DomainMessages, []string{"session00007"}, map[string][]contracts.Message(nil),
			func(snapshot contracts.Snapshot) any { return snapshot.Messages }},
		{contracts.DomainSettings, nil, contracts.Settings{},
			func(snapshot contracts.Snapshot) any { return snapshot.Settings }},
		{contracts.DomainModels, nil, []contracts.Model(nil),
			func(snapshot contracts.Snapshot) any { return snapshot.Models }},
	}
	for _, test := range cases {
		reply := decodeDomainReply(t, host.call(hostauth.Read, http.MethodGet, domainStatePath(test.domain, test.sessions...), ""))
		if reply.Domain != string(test.domain) {
			t.Fatalf("%s reply states domain %q", test.domain, reply.Domain)
		}
		got := decodeValue(t, reply.Value, test.empty)
		snapshot, err := core.Snapshot(t.Context(), test.sessions...)
		if err != nil {
			t.Fatal(err)
		}
		if test.domain == contracts.DomainModels && (len(snapshot.Models) != 1 || snapshot.Models[0].ID != "reading/reader") {
			t.Fatalf("saved models: %+v", snapshot.Models)
		}
		encoded, err := json.Marshal(test.field(snapshot))
		if err != nil {
			t.Fatal(err)
		}
		want := decodeValue(t, encoded, test.empty)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s value = %+v, want the snapshot's %+v", test.domain, got, want)
		}
	}
}

func TestDomainStateSessionScopeFiltersViews(t *testing.T) {
	t.Parallel()
	core := openSnapshotHost(t, domainData())
	host := serveTestHost(t, core)

	messages := decodeDomainReply(t, host.call(hostauth.Read, http.MethodGet, domainStatePath(contracts.DomainMessages, "session00007"), ""))
	var mentioned map[string][]contracts.Message
	if err := json.Unmarshal(messages.Value, &mentioned); err != nil {
		t.Fatal(err)
	}
	if len(mentioned) != 1 || len(mentioned["session00007"]) != 1 {
		t.Fatalf("scoped messages = %+v, want only session00007's", mentioned)
	}
	if _, leaked := mentioned["session00009"]; leaked {
		t.Fatal("a scoped read returned another session's messages")
	}

	sessions := decodeDomainReply(t, host.call(hostauth.Read, http.MethodGet, domainStatePath(contracts.DomainSessions, "session00007"), ""))
	var listed []contracts.Session
	if err := json.Unmarshal(sessions.Value, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 {
		t.Fatalf("scoped sessions = %d entries, want the whole list of 2", len(listed))
	}
	for _, session := range listed {
		switch session.ID {
		case "session00007":
			if session.Goal == nil || session.Goal.Objective != "keep the goal" {
				t.Fatalf("the selected session lost its goal: %+v", session.Goal)
			}
		case "session00009":
			if session.Goal != nil {
				t.Fatalf("a session outside the scope kept its goal: %+v", session.Goal)
			}
		}
	}

	tooMany := url.Values{}
	for i := 0; i <= maxSessionScopeIDs; i++ {
		tooMany.Add("sessionId", "s_"+strconv.Itoa(i))
	}
	before := testStatus(t, core)
	if recorder := host.call(hostauth.Read, http.MethodGet, "/v1/state/messages?"+tooMany.Encode(), ""); recorder.Code != http.StatusBadRequest {
		t.Fatalf("%d session IDs answered %d, want 400", maxSessionScopeIDs+1, recorder.Code)
	}
	if after := testStatus(t, core); after != before {
		t.Fatal("invalid query changed host state")
	}
}

func TestDomainStateRevisionAndSequenceDoNotLeadSnapshot(t *testing.T) {
	t.Parallel()
	core := openSnapshotHost(t, domainData())
	host := serveTestHost(t, core)
	reply := decodeDomainReply(t, host.call(hostauth.Read, http.MethodGet, domainStatePath(contracts.DomainSettings), ""))
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if reply.Revision != snapshot.Revision {
		t.Fatalf("reply revision = %d, snapshot revision = %d", reply.Revision, snapshot.Revision)
	}
	status := testStatus(t, core)
	revision, sequence := status.Revision, status.Sequence
	if reply.Revision > revision {
		t.Fatalf("reply revision %d leads the snapshot's %d", reply.Revision, revision)
	}
	if reply.Sequence > sequence {
		t.Fatalf("reply sequence %d leads the host's %d", reply.Sequence, sequence)
	}
	if reply.Sequence != sequence {
		t.Fatalf("without concurrent writes reply sequence = %d, want %d", reply.Sequence, sequence)
	}
}

func TestDomainStateClientReadsOneDomain(t *testing.T) {
	t.Parallel()
	core := openSnapshotHost(t, domainData())
	devices, token := testPairedDevices(t, hostauth.Read)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })

	reply, err := client.State(t.Context(), string(contracts.DomainMessages), "session00007")
	if err != nil {
		t.Fatalf("client state read failed: %v", err)
	}
	if reply.Domain != "messages" || reply.Revision != testStatus(t, core).Revision || reply.Sequence != testStatus(t, core).Sequence {
		t.Fatalf("client state reply = %+v", reply)
	}
	var mentioned map[string][]contracts.Message
	if err := json.Unmarshal(reply.Value, &mentioned); err != nil {
		t.Fatal(err)
	}
	if len(mentioned) != 1 || len(mentioned["session00007"]) != 1 {
		t.Fatalf("client state value = %+v", mentioned)
	}

	if _, err := client.State(t.Context(), "not-a-domain"); err == nil {
		t.Fatal("a client read of an unknown domain succeeded")
	} else if !containsStatus(err, http.StatusBadRequest) {
		t.Fatalf("unknown domain answered %v, want HTTP 400", err)
	}
	if _, err := client.State(t.Context(), "  "); err == nil {
		t.Fatal("a client read of an empty domain succeeded")
	}

	if revision := client.SnapshotRevision(); revision != 0 {
		t.Fatalf("mirror revision before a snapshot = %d", revision)
	}
	if _, err := client.Snapshot(t.Context()); err != nil {
		t.Fatal(err)
	}
	if revision := client.SnapshotRevision(); revision != reply.Revision {
		t.Fatalf("mirror revision = %d, want the fetched revision", revision)
	}
}

func containsStatus(err error, status int) bool {
	return err != nil && strings.Contains(err.Error(), "HTTP "+strconv.Itoa(status))
}
