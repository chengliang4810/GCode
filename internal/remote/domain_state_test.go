package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"gcode/internal/contracts"
)

// domainStateCore answers the per-domain read from a fixed snapshot and records
// the scope every read asked for, so a test can prove the endpoint reused its
// caller's session scope instead of inventing its own.
type domainStateCore struct {
	contracts.Service
	mu       sync.Mutex
	snapshot contracts.Snapshot
	sequence uint64
	scopes   [][]string
}

func (c *domainStateCore) Snapshot(_ context.Context, sessionIDs ...string) (contracts.Snapshot, error) {
	c.mu.Lock()
	c.scopes = append(c.scopes, slices.Clone(sessionIDs))
	source := c.snapshot
	c.mu.Unlock()
	// The same projection the engine applies: an empty selection is a global
	// summary, a named selection carries that session's detail and nothing else.
	return contracts.CloneSnapshot(contracts.SessionProjection(source, sessionIDs)), nil
}

func (c *domainStateCore) HostStatus(context.Context) (contracts.HostStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return contracts.HostStatus{Revision: c.snapshot.Revision, Sequence: c.sequence}, nil
}

func (c *domainStateCore) recordedScopes() [][]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.scopes)
}

func (c *domainStateCore) counters() (revision, sequence uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshot.Revision, c.sequence
}

// newDomainStateCore builds a snapshot holding two sessions with private goals,
// so a scope test can tell "the goal is still there" from "the projection hid
// it", plus the two domains whose values are easiest to compare field by field.
func newDomainStateCore() *domainStateCore {
	core := &domainStateCore{sequence: 118}
	core.snapshot = contracts.Snapshot{
		Revision: 903,
		Sessions: []contracts.Session{
			{ID: "s_7", Title: "Selected", Status: contracts.Working,
				Goal: &contracts.SessionGoal{ID: "g_7", Objective: "keep the goal"}},
			{ID: "s_9", Title: "Other", Status: contracts.Idle,
				Goal: &contracts.SessionGoal{ID: "g_9", Objective: "scoped out"}},
		},
		Messages: map[string][]contracts.Message{
			"s_7": {{ID: "m_7", SessionID: "s_7", Role: "user",
				Blocks: []contracts.Block{{ID: "b_7", Kind: "text", Text: "hello"}}}},
			"s_9": {{ID: "m_9", SessionID: "s_9", Role: "assistant",
				Blocks: []contracts.Block{{ID: "b_9", Kind: "text", Text: "hi"}}}},
		},
		Settings: contracts.Settings{WorkflowMode: "onDemand", SidebarWidth: 280, ShowIcons: true},
		Models: []contracts.Model{{ID: "model_1", ProviderID: "provider_1", Label: "Model One",
			ReasoningLevels: []string{"low", "high"}, ContextLimit: 200_000}},
	}
	return core
}

// newDomainStateHost is one handler over that core with a device for every scope.
func newDomainStateHost(t *testing.T, core contracts.Service) *authzHost {
	t.Helper()
	devices := testDevices(t)
	tokens := map[Scope]string{}
	for _, scope := range []Scope{ScopeAdmin, ScopeRead, ScopeControl} {
		tokens[scope] = testDeviceToken(t, devices, scope)
	}
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	return &authzHost{handler: handler, devices: devices, tokens: tokens}
}

func domainStatePath(domain contracts.PatchDomain, sessionIDs ...string) string {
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
	core := newDomainStateCore()
	core.snapshot.Metrics = map[string]contracts.ConversationMetrics{
		"s_7": {OwnTurns: map[string]contracts.ExecutionMetrics{"turn": {Totals: contracts.ModelRequestTotals{Input: 120}}}},
		"s_9": {Own: contracts.ExecutionMetrics{Totals: contracts.ModelRequestTotals{Input: 40}}},
	}
	fixture := newDomainStateHost(t, core)
	host := httptest.NewServer(fixture.handler)
	t.Cleanup(host.Close)
	client, err := NewClient(host.URL, fixture.tokens[ScopeRead])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	result, err := client.ReadConversationMetrics(t.Context(), "s_7")
	if err != nil {
		t.Fatal(err)
	}
	if result.Revision != core.snapshot.Revision || len(result.Metrics) != 1 || result.Metrics["s_7"].OwnTurns["turn"].Totals.Input != 120 {
		t.Fatalf("conversation metrics = %+v", result)
	}
	if scopes := core.recordedScopes(); !reflect.DeepEqual(scopes, [][]string{{"s_7"}}) {
		t.Fatalf("metrics request scope = %v", scopes)
	}
}

func decodeDomainReply(t *testing.T, recorder *httptest.ResponseRecorder) contracts.DomainValueReply {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("state read answered %d: %s", recorder.Code, recorder.Body.String())
	}
	var reply contracts.DomainValueReply
	if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil {
		t.Fatalf("state read is not a domain value reply: %v (%s)", err, recorder.Body.String())
	}
	return reply
}

// decodeValue round-trips one raw value into a fresh value of the same shape,
// which is how "every field equals" is checked without comparing time.Time
// locations or nil-versus-empty encodings.
func decodeValue(t *testing.T, raw json.RawMessage, empty any) any {
	t.Helper()
	pointer := reflect.New(reflect.TypeOf(empty))
	if err := json.Unmarshal(raw, pointer.Interface()); err != nil {
		t.Fatalf("domain value is not decodable as %T: %v (%s)", empty, err, raw)
	}
	return pointer.Elem().Interface()
}

// 作用域矩阵：read/control/admin 都能读一个域；没有凭据 401；缺协议头 426。
func TestDomainStateScopeMatrix(t *testing.T) {
	t.Parallel()
	host := newDomainStateHost(t, newDomainStateCore())
	for _, scope := range []Scope{ScopeRead, ScopeControl, ScopeAdmin} {
		if recorder := host.call(scope, http.MethodGet, domainStatePath(contracts.DomainSessions), ""); recorder.Code != http.StatusOK {
			t.Fatalf("a %s device answered %d reading sessions, want 200", scope, recorder.Code)
		}
	}
	if recorder := host.callWith("", http.MethodGet, domainStatePath(contracts.DomainSessions), "", true); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("a request without a device token answered %d, want 401", recorder.Code)
	}
	if recorder := host.callWith(ScopeAdmin, http.MethodGet, domainStatePath(contracts.DomainSessions), "", false); recorder.Code != http.StatusUpgradeRequired {
		t.Fatalf("a request without the protocol header answered %d, want 426", recorder.Code)
	}
	// 未知域用 400 表达，绝不用 404——404 留给"没有这条路由"。
	if recorder := host.call(ScopeRead, http.MethodGet, domainStatePath("not-a-domain"), ""); recorder.Code != http.StatusBadRequest {
		t.Fatalf("an unknown domain answered %d, want 400 (never 404)", recorder.Code)
	}
}

// 未知域的拒绝必须给出可选的域清单，且清单里的每一项都真的能读。
func TestDomainStateUnknownDomainAnswersAcceptList(t *testing.T) {
	t.Parallel()
	host := newDomainStateHost(t, newDomainStateCore())
	recorder := host.call(ScopeRead, http.MethodGet, domainStatePath("not-a-domain"), "")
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
	if got := body.Accept; !slices.Equal(got, contracts.DomainNames()) {
		t.Fatalf("accept = %v, want DomainNames() %v", got, contracts.DomainNames())
	}
	if len(body.Accept) != len(contracts.AllPatchDomains) {
		t.Fatalf("accept lists %d domains, AllPatchDomains has %d", len(body.Accept), len(contracts.AllPatchDomains))
	}
	if body.Message == "" {
		t.Fatal("an unknown-domain refusal carries no message")
	}
	// The accept list is a contract, not decoration: every name in it resolves.
	for _, name := range body.Accept {
		if recorder := host.call(ScopeRead, http.MethodGet, domainStatePath(contracts.PatchDomain(name)), ""); recorder.Code != http.StatusOK {
			t.Fatalf("accept names %q but reading it answered %d: %s", name, recorder.Code, recorder.Body.String())
		}
	}
}

// 值一致性：端点给的 value 就是这个域在快照里的值，逐字段相等。
func TestDomainStateValueMatchesSnapshot(t *testing.T) {
	t.Parallel()
	core := newDomainStateCore()
	host := newDomainStateHost(t, core)
	cases := []struct {
		domain   contracts.PatchDomain
		sessions []string
		empty    any
		field    func(contracts.Snapshot) any
	}{
		{contracts.DomainSessions, nil, []contracts.Session(nil),
			func(snapshot contracts.Snapshot) any { return snapshot.Sessions }},
		{contracts.DomainMessages, []string{"s_7"}, map[string][]contracts.Message(nil),
			func(snapshot contracts.Snapshot) any { return snapshot.Messages }},
		{contracts.DomainSettings, nil, contracts.Settings{},
			func(snapshot contracts.Snapshot) any { return snapshot.Settings }},
		{contracts.DomainModels, nil, []contracts.Model(nil),
			func(snapshot contracts.Snapshot) any { return snapshot.Models }},
	}
	for _, test := range cases {
		reply := decodeDomainReply(t, host.call(ScopeRead, http.MethodGet, domainStatePath(test.domain, test.sessions...), ""))
		if reply.Domain != string(test.domain) {
			t.Fatalf("%s reply states domain %q", test.domain, reply.Domain)
		}
		got := decodeValue(t, reply.Value, test.empty)
		// Compare against exactly what that scope's snapshot holds, after the
		// same JSON round trip, so a field that silently changed would differ.
		snapshot, err := core.Snapshot(t.Context(), test.sessions...)
		if err != nil {
			t.Fatal(err)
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

// scope 过滤：带 sessionId 的读取与订阅者的视图一致——正文只含选中会话，
// 会话列表不缩短，但非作用域会话的私有目标按投影规则清空。
func TestDomainStateSessionScopeFiltersViews(t *testing.T) {
	t.Parallel()
	core := newDomainStateCore()
	host := newDomainStateHost(t, core)

	messages := decodeDomainReply(t, host.call(ScopeRead, http.MethodGet, domainStatePath(contracts.DomainMessages, "s_7"), ""))
	var mentioned map[string][]contracts.Message
	if err := json.Unmarshal(messages.Value, &mentioned); err != nil {
		t.Fatal(err)
	}
	if len(mentioned) != 1 || len(mentioned["s_7"]) != 1 {
		t.Fatalf("scoped messages = %+v, want only s_7's", mentioned)
	}
	if _, leaked := mentioned["s_9"]; leaked {
		t.Fatal("a scoped read returned another session's messages")
	}

	sessions := decodeDomainReply(t, host.call(ScopeRead, http.MethodGet, domainStatePath(contracts.DomainSessions, "s_7"), ""))
	var listed []contracts.Session
	if err := json.Unmarshal(sessions.Value, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 {
		t.Fatalf("scoped sessions = %d entries, want the whole list of 2", len(listed))
	}
	for _, session := range listed {
		switch session.ID {
		case "s_7":
			if session.Goal == nil || session.Goal.Objective != "keep the goal" {
				t.Fatalf("the selected session lost its goal: %+v", session.Goal)
			}
		case "s_9":
			if session.Goal != nil {
				t.Fatalf("a session outside the scope kept its goal: %+v", session.Goal)
			}
		}
	}

	// The core saw the caller's scope, verbatim: the endpoint did not invent one.
	if scopes := core.recordedScopes(); len(scopes) != 2 ||
		!slices.Equal(scopes[0], []string{"s_7"}) || !slices.Equal(scopes[1], []string{"s_7"}) {
		t.Fatalf("the core was asked for scopes %v, want [s_7] twice", scopes)
	}

	// A scope beyond the protocol limit is refused by the same rule the event
	// stream applies, not silently truncated.
	tooMany := url.Values{}
	for i := 0; i <= maxSessionScopeIDs; i++ {
		tooMany.Add("sessionId", "s_"+strconv.Itoa(i))
	}
	recorded := len(core.recordedScopes())
	if recorder := host.call(ScopeRead, http.MethodGet, "/v1/state/messages?"+tooMany.Encode(), ""); recorder.Code != http.StatusBadRequest {
		t.Fatalf("%d session IDs answered %d, want 400", maxSessionScopeIDs+1, recorder.Code)
	}
	if after := core.recordedScopes(); len(after) != recorded {
		t.Fatalf("an oversized scope reached the core: %v", after[recorded:])
	}
}

// revision/sequence 只能等于或落后于同一时刻的快照，绝不能超前。
func TestDomainStateRevisionAndSequenceDoNotLeadSnapshot(t *testing.T) {
	t.Parallel()
	core := newDomainStateCore()
	host := newDomainStateHost(t, core)
	reply := decodeDomainReply(t, host.call(ScopeRead, http.MethodGet, domainStatePath(contracts.DomainSettings), ""))
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if reply.Revision != snapshot.Revision {
		t.Fatalf("reply revision = %d, snapshot revision = %d", reply.Revision, snapshot.Revision)
	}
	revision, sequence := core.counters()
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

// 客户端按域取的往返：拿到同形状的回复，未知域如实失败，本地镜像的 revision
// 由只读访问器给出。
func TestDomainStateClientReadsOneDomain(t *testing.T) {
	t.Parallel()
	core := newDomainStateCore()
	devices, token := testPairedDevices(t, ScopeRead)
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

	reply, err := client.State(t.Context(), string(contracts.DomainMessages), "s_7")
	if err != nil {
		t.Fatalf("client state read failed: %v", err)
	}
	if reply.Domain != "messages" || reply.Revision != 903 || reply.Sequence != 118 {
		t.Fatalf("client state reply = %+v", reply)
	}
	var mentioned map[string][]contracts.Message
	if err := json.Unmarshal(reply.Value, &mentioned); err != nil {
		t.Fatal(err)
	}
	if len(mentioned) != 1 || len(mentioned["s_7"]) != 1 {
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

	// The mirror starts empty; once a snapshot arrives the accessor reports it.
	if revision := client.SnapshotRevision(); revision != 0 {
		t.Fatalf("mirror revision before a snapshot = %d", revision)
	}
	if _, err := client.Snapshot(t.Context()); err != nil {
		t.Fatal(err)
	}
	if revision := client.SnapshotRevision(); revision != 903 {
		t.Fatalf("mirror revision = %d, want the fetched 903", revision)
	}
}

func containsStatus(err error, status int) bool {
	return err != nil && strings.Contains(err.Error(), "HTTP "+strconv.Itoa(status))
}
