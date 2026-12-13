package remote

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

// RM4 的翻牌验收：协议常量 2、426 矩阵、外壳预算与尾部裁剪、正文分页与客户端往返。
//
// 这些断言刻意写死数字 2 而不是引用 contracts.RemoteProtocolVersion：门禁证明的是
// "线上说 2"，常量跟着改一下就能让引用式断言变绿，写死的数字不会。

// protocolV2Core is a core with a fixed snapshot and host counters, shaped so a
// shell has to trim its tails and a transcript has to page.
type protocolV2Core struct{ *domainStateCore }

func newProtocolV2Core(sessions, messagesPerSession, textBytes int) *protocolV2Core {
	core := &domainStateCore{sequence: 4242}
	core.snapshot = contracts.Snapshot{
		SchemaVersion: contracts.SchemaVersion,
		Revision:      901,
		Messages:      map[string][]contracts.Message{},
		SessionGroups: []contracts.SessionGroup{{ID: "group-research", Title: "Research", Order: 1}},
		Settings:      contracts.Settings{WorkflowMode: "onDemand", SidebarWidth: 280, ShowIcons: true},
		Models: []contracts.Model{{
			ID: "model_1", ProviderID: "provider_1", Label: "Model One",
			ReasoningLevels: []string{"low", "high"}, ContextLimit: 200_000,
		}},
		Providers: []contracts.Provider{{ID: "provider_1", Name: "Provider", Status: "connected", Enabled: true}},
	}
	for index := 0; index < sessions; index++ {
		id := fmt.Sprintf("s_%02d", index)
		core.snapshot.Sessions = append(core.snapshot.Sessions, contracts.Session{
			ID: id, Title: fmt.Sprintf("Conversation %02d with a realistic title", index),
			ProjectID: "project_1", DeviceID: "local", ModelID: "model_1",
			ReasoningLevel: "high", Branch: "main", Status: contracts.Idle,
			CreatedAt:   time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC),
			UpdatedAt:   time.Date(2026, 11, 25, 9, index, 0, 0, time.UTC),
			LastOutcome: "completed",
		})
		messages := make([]contracts.Message, messagesPerSession)
		for position := range messages {
			messages[position] = contracts.Message{
				ID:        fmt.Sprintf("m_%02d_%03d", index, position+1),
				SessionID: id,
				TurnID:    fmt.Sprintf("turn_%03d", position+1),
				Role:      []string{"user", "assistant"}[position%2],
				CreatedAt: time.Date(2026, 11, 25, 9, 0, position, 0, time.UTC),
				Blocks: []contracts.Block{{
					ID:   fmt.Sprintf("b_%02d_%03d", index, position+1),
					Kind: "text",
					// 正文按条编号，避免整段重复文本被 gzip 压成只剩几个字节：
					// 门禁要量的外壳体积不能靠"内容恰好重复"才达标。
					Text: fmt.Sprintf("第 %d 条正文：%s", position+1, strings.Repeat(fmt.Sprintf("w%d ", position), max(textBytes/4, 1))),
				}},
			}
		}
		if messagesPerSession > 0 {
			core.snapshot.Messages[id] = messages
		}
	}
	return &protocolV2Core{domainStateCore: core}
}

func newProtocolV2Host(t *testing.T, core *protocolV2Core) *authzHost {
	t.Helper()
	return newDomainStateHost(t, core.domainStateCore)
}

// Simulate one host event immediately after each snapshot read. Revision and
// sequence advance in lockstep in this fixture, so the shell cannot cover a
// sequence greater than its revision.
type advancingShellCore struct{ *domainStateCore }

func (c *advancingShellCore) Snapshot(ctx context.Context, sessionIDs ...string) (contracts.Snapshot, error) {
	snapshot, err := c.domainStateCore.Snapshot(ctx, sessionIDs...)
	c.mu.Lock()
	c.snapshot.Revision++
	c.sequence++
	c.mu.Unlock()
	return snapshot, err
}

func TestProtocolV2ShellSequenceCannotSkipConcurrentChanges(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sessions int
		query    string
	}{
		{"empty host", 0, ""},
		{"implicit scope", 1, ""},
		{"explicit scope", 1, "&sessionId=s_00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := &advancingShellCore{newProtocolV2Core(tc.sessions, 1, 16).domainStateCore}
			core.sequence = core.snapshot.Revision
			host := newDomainStateHost(t, core)
			recorder := host.call(ScopeRead, http.MethodGet, "/v1/snapshot?shell=1"+tc.query, "")
			if recorder.Code != http.StatusOK {
				t.Fatalf("shell answered %d: %s", recorder.Code, recorder.Body.String())
			}
			shell := decodeBody[contracts.ShellSnapshot](t, recorder)
			if shell.Sequence == 0 || shell.Sequence > shell.Revision {
				t.Fatalf("sequence %d not covered by revision %d", shell.Sequence, shell.Revision)
			}
			if tc.query != "" && len(core.recordedScopes()) != 1 {
				t.Fatalf("explicit scope read more than once: %v", core.recordedScopes())
			}
		})
	}
}

func decodeBody[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var body T
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not the expected shape: %v (%s)", err, recorder.Body.String())
	}
	return body
}

// 握手必须报 current=2/min=2（协议 §10.2），且仍然不需要凭据。
func TestProtocolV2HandshakeReportsTwo(t *testing.T) {
	t.Parallel()
	host := newProtocolV2Host(t, newProtocolV2Core(12, 0, 0))
	recorder := host.callWith("", http.MethodGet, "/v1/handshake", "", false)
	if recorder.Code != http.StatusOK {
		t.Fatalf("handshake answered %d: %s", recorder.Code, recorder.Body.String())
	}
	body := decodeBody[struct {
		Protocol struct {
			Current int `json:"current"`
			Min     int `json:"min"`
		} `json:"protocol"`
		Limits struct {
			ScopeSessions int `json:"scopeSessions"`
			CommandBytes  int `json:"commandBytes"`
		} `json:"limits"`
	}](t, recorder)
	if body.Protocol.Current != 2 || body.Protocol.Min != 2 {
		t.Fatalf("protocol = %+v, want current=2 min=2", body.Protocol)
	}
	if body.Limits.ScopeSessions != maxSessionScopeIDs || body.Limits.CommandBytes != maxCommandBytes {
		t.Fatalf("limits = %+v", body.Limits)
	}
	if recorder.Body.Len() > HandshakeBudget {
		t.Fatalf("handshake body = %d B, budget %d", recorder.Body.Len(), HandshakeBudget)
	}
}

// 缺失或旧版本一律 426，且拒绝体里写明 accept=[2]；受保护路由无一例外。
func TestProtocolV2MismatchAnswers426WithAcceptTwo(t *testing.T) {
	t.Parallel()
	host := newProtocolV2Host(t, newProtocolV2Core(2, 4, 32))
	protected := []struct {
		method, path, body string
		// reachable marks a route whose handler this fixture can actually run;
		// a command would need a core that executes, which this fixture is not.
		reachable bool
	}{
		{method: http.MethodGet, path: "/v1/health", reachable: true},
		{method: http.MethodGet, path: "/v1/devices", reachable: true},
		{method: http.MethodGet, path: "/v1/snapshot", reachable: true},
		{method: http.MethodGet, path: "/v1/snapshot?shell=1", reachable: true},
		{method: http.MethodGet, path: "/v1/state/sessions", reachable: true},
		{method: http.MethodGet, path: "/v1/state/messages?sessionId=s_00&limit=2", reachable: true},
		{method: http.MethodPost, path: "/v1/commands",
			body: `{"commandId":"c_1","command":{"kind":"settings.update"}}`},
	}
	for _, route := range protected {
		for _, test := range []struct {
			name    string
			version string
			present bool
			got     int
		}{
			{"missing header", "", false, 0},
			{"stale version 1", "1", true, 1},
			{"unknown version 3", "3", true, 3},
		} {
			request := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
			if route.body != "" {
				request.Header.Set("Content-Type", "application/json")
			}
			request.Header.Set("Authorization", "Bearer "+host.tokens[ScopeAdmin])
			if test.present {
				request.Header.Set(ProtocolHeader, test.version)
			}
			recorder := httptest.NewRecorder()
			host.handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusUpgradeRequired {
				t.Fatalf("%s %s with %s answered %d, want 426", route.method, route.path, test.name, recorder.Code)
			}
			body := decodeBody[ProtocolError](t, recorder)
			if body.Error != ErrProtocol.Error() {
				t.Fatalf("%s %s: error = %q", route.method, route.path, body.Error)
			}
			if len(body.Accept) != 1 || body.Accept[0] != 2 {
				t.Fatalf("%s %s: accept = %v, want [2]", route.method, route.path, body.Accept)
			}
			if body.Got != test.got {
				t.Fatalf("%s %s: got = %d, want %d", route.method, route.path, body.Got, test.got)
			}
			if body.Message == "" {
				t.Fatalf("%s %s: 426 carries no actionable message", route.method, route.path)
			}
		}
		// 说 2 就能过这道门（范围/凭据由别的门负责）。
		if route.reachable {
			if recorder := host.call(ScopeAdmin, route.method, route.path, route.body); recorder.Code == http.StatusUpgradeRequired {
				t.Fatalf("%s %s refused a client that states 2", route.method, route.path)
			}
		}
	}
	// 握手与配对是唯一的两个"还没有版本"的端点，它们照常应答。
	if recorder := host.callWith("", http.MethodGet, "/v1/handshake", "", false); recorder.Code != http.StatusOK {
		t.Fatalf("handshake without a version answered %d", recorder.Code)
	}
	if got := host.call(ScopeAdmin, http.MethodGet, "/v1/health", "").Header().Get(ProtocolHeader); got != "2" {
		t.Fatalf("response protocol header = %q, want 2", got)
	}
}

// 首屏外壳：12 会话 × 每会话 40 条长正文时预算必须守住，尾条被削减并如实报告。
func TestProtocolV2ShellStaysWithinBudgetAndReportsTruncatedTail(t *testing.T) {
	t.Parallel()
	host := newProtocolV2Host(t, newProtocolV2Core(12, 40, 400))
	recorder := host.call(ScopeRead, http.MethodGet, "/v1/snapshot?shell=1", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("shell answered %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Body.Len() > contracts.ShellSnapshotBytes {
		t.Fatalf("shell = %d B, budget %d", recorder.Body.Len(), contracts.ShellSnapshotBytes)
	}
	shell := decodeBody[contracts.ShellSnapshot](t, recorder)
	if len(shell.Sessions) != 12 {
		t.Fatalf("shell carries %d sessions, want all 12", len(shell.Sessions))
	}
	if !shell.TailTruncated {
		t.Fatalf("a 12×40×400 B transcript fit %d tails inside %d B", shell.Tail, contracts.ShellSnapshotBytes)
	}
	if shell.Tail < 1 || shell.Tail >= contracts.ShellTailMessages {
		t.Fatalf("tail = %d, want 1…%d after trimming", shell.Tail, contracts.ShellTailMessages-1)
	}
	for id, messages := range shell.Messages {
		if len(messages) != shell.Tail {
			t.Fatalf("%s carries %d tail messages, the shell reports tail=%d", id, len(messages), shell.Tail)
		}
		// 保留的必须是尾部：最后一条等于完整正文的最后一条。
		last := fmt.Sprintf("m_%s_040", strings.TrimPrefix(id, "s_"))
		if messages[len(messages)-1].ID != last {
			t.Fatalf("%s tail ends at %s, want the newest %s", id, messages[len(messages)-1].ID, last)
		}
	}
	if shell.Revision != 901 || shell.Sequence != 4242 {
		t.Fatalf("shell counters = rev %d seq %d", shell.Revision, shell.Sequence)
	}
	// 懒域清单：外壳带的三节不在里面，其余每一个域都在，且都能按域取到。
	for _, domain := range []string{"sessions", "sessionGroups", "messages"} {
		for _, lazy := range shell.Lazy {
			if lazy == domain {
				t.Fatalf("lazy lists %q, which the shell already carries", domain)
			}
		}
	}
	if len(shell.Lazy) != len(contracts.AllPatchDomains)-3 {
		t.Fatalf("lazy lists %d domains, want %d", len(shell.Lazy), len(contracts.AllPatchDomains)-3)
	}
	for _, domain := range shell.Lazy {
		if recorder := host.call(ScopeRead, http.MethodGet, domainStatePath(contracts.PatchDomain(domain)), ""); recorder.Code != http.StatusOK {
			t.Fatalf("lazy names %q but reading it answered %d", domain, recorder.Code)
		}
	}
	gzipped, err := gzipBytes(recorder.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("shell: %d B raw / %d B gzip, tail=%d, sessions=%d (12×40×400 B fixture)",
		recorder.Body.Len(), gzipped, shell.Tail, len(shell.Sessions))
	if gzipped > 4096 {
		t.Fatalf("shell gzip = %d B, gate R3 budget 4096 B", gzipped)
	}
}

// 短会话没有被裁：tailTruncated=false，每会话正文原样全带。
func TestProtocolV2ShellKeepsShortTranscriptsWhole(t *testing.T) {
	t.Parallel()
	host := newProtocolV2Host(t, newProtocolV2Core(12, 2, 16))
	recorder := host.call(ScopeRead, http.MethodGet, "/v1/snapshot?shell=1", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("shell answered %d: %s", recorder.Code, recorder.Body.String())
	}
	shell := decodeBody[contracts.ShellSnapshot](t, recorder)
	if shell.TailTruncated {
		t.Fatalf("nothing was trimmed but tailTruncated is set (tail=%d)", shell.Tail)
	}
	if shell.Tail != contracts.ShellTailMessages {
		t.Fatalf("tail = %d, want the full %d", shell.Tail, contracts.ShellTailMessages)
	}
	if len(shell.Messages) != 12 {
		t.Fatalf("shell carries %d conversations, want 12", len(shell.Messages))
	}
	for id, messages := range shell.Messages {
		if len(messages) != 2 {
			t.Fatalf("%s carries %d messages, want both", id, len(messages))
		}
	}
	t.Logf("short shell: %d B raw, tail=%d", recorder.Body.Len(), shell.Tail)
}

// 外壳连"零尾部"都塞不下的诚实失败：类型化拒绝，不是超预算的巨大响应。
func TestProtocolV2ShellOverBudgetIsRefused(t *testing.T) {
	t.Parallel()
	core := newProtocolV2Core(12, 0, 0)
	// 12 条会话各自带一段巨大的私有目标，光外壳就超过 16 KiB。
	for index := range core.snapshot.Sessions {
		core.snapshot.Sessions[index].Goal = &contracts.SessionGoal{
			ID: fmt.Sprintf("g_%02d", index), Objective: strings.Repeat("目标正文 ", 400),
		}
	}
	host := newProtocolV2Host(t, core)
	recorder := host.call(ScopeRead, http.MethodGet, "/v1/snapshot?shell=1", "")
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("an over-budget shell answered %d, want 500: %s", recorder.Code, recorder.Body.String())
	}
	body := decodeBody[ProtocolError](t, recorder)
	if body.Error != "shell-over-budget" || body.Message == "" {
		t.Fatalf("over-budget refusal = %+v", body)
	}
	// 完整快照照样能取：拒绝只针对"外壳"这一种表示。
	if recorder := host.call(ScopeRead, http.MethodGet, "/v1/snapshot", ""); recorder.Code != http.StatusOK {
		t.Fatalf("the full snapshot answered %d after the shell refusal", recorder.Code)
	}
}

// shell 参数只接受 1：别的值不能被猜成"完整快照"。
func TestProtocolV2ShellSelectorRejectsOtherValues(t *testing.T) {
	t.Parallel()
	host := newProtocolV2Host(t, newProtocolV2Core(2, 2, 16))
	recorder := host.call(ScopeRead, http.MethodGet, "/v1/snapshot?shell=0", "")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("shell=0 answered %d, want 400", recorder.Code)
	}
	if body := decodeBody[ProtocolError](t, recorder); body.Error != "invalid-request" || body.Message == "" {
		t.Fatalf("shell=0 refusal = %+v", body)
	}
}

// 正文分页：limit 取一页，after 续接，拼起来等于完整正文，锚点错与参数错都如实拒绝。
func TestProtocolV2MessagePagesContinueFromAnchor(t *testing.T) {
	t.Parallel()
	core := newProtocolV2Core(2, 50, 64)
	host := newProtocolV2Host(t, core)
	var collected []string
	after := ""
	pages := 0
	for {
		path := "/v1/state/messages?sessionId=s_00&limit=20"
		if after != "" {
			path += "&after=" + after
		}
		recorder := host.call(ScopeRead, http.MethodGet, path, "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("page %d answered %d: %s", pages, recorder.Code, recorder.Body.String())
		}
		page := decodeBody[contracts.MessagePage](t, recorder)
		pages++
		if page.SessionID != "s_00" || page.Revision != 901 || page.Sequence != 4242 {
			t.Fatalf("page %d states %+v", pages, page)
		}
		if page.After != after {
			t.Fatalf("page %d echoes after=%q, want %q", pages, page.After, after)
		}
		if page.Total != 50 {
			t.Fatalf("page %d total = %d, want 50", pages, page.Total)
		}
		for _, message := range page.Messages {
			if message.SessionID != "s_00" {
				t.Fatalf("page %d carried %q of another conversation", pages, message.SessionID)
			}
			collected = append(collected, message.ID)
		}
		if !page.HasMore {
			if page.NextAfter != page.Messages[len(page.Messages)-1].ID {
				t.Fatalf("the last page's nextAfter = %q", page.NextAfter)
			}
			break
		}
		if len(page.Messages) != 20 {
			t.Fatalf("page %d carries %d messages, want 20", pages, len(page.Messages))
		}
		if page.NextAfter == "" || page.NextAfter == after {
			t.Fatalf("page %d nextAfter = %q, which cannot continue", pages, page.NextAfter)
		}
		after = page.NextAfter
		if pages > 10 {
			t.Fatal("paging did not terminate")
		}
	}
	if pages != 3 {
		t.Fatalf("50 messages in pages of 20 took %d pages, want 3", pages)
	}
	if len(collected) != 50 {
		t.Fatalf("pages carried %d messages, want 50", len(collected))
	}
	for index, id := range collected {
		if want := fmt.Sprintf("m_00_%03d", index+1); id != want {
			t.Fatalf("message %d = %q, want %q (pages must not overlap or skip)", index, id, want)
		}
	}

	// 只有这一个会话的正文被取到：分页不跨会话。
	if recorded := core.recordedScopes(); len(recorded) == 0 || len(recorded[len(recorded)-1]) != 1 {
		t.Fatalf("page reads reached the core with scopes %v", recorded)
	}
}

// 分页参数与锚点的拒绝路径：都不是"悄悄给一份看起来对的内容"。
func TestProtocolV2MessagePageRefusesBadRequests(t *testing.T) {
	t.Parallel()
	host := newProtocolV2Host(t, newProtocolV2Core(2, 5, 32))
	for _, test := range []struct {
		name string
		path string
		code string
	}{
		{"unknown anchor", "/v1/state/messages?sessionId=s_00&limit=2&after=m_missing", "message-anchor-unknown"},
		{"no session", "/v1/state/messages?limit=2", "invalid-request"},
		{"two sessions", "/v1/state/messages?sessionId=s_00&sessionId=s_01&limit=2", "invalid-request"},
		{"zero limit", "/v1/state/messages?sessionId=s_00&limit=0", "invalid-request"},
		{"limit too large", "/v1/state/messages?sessionId=s_00&limit=" + strconv.Itoa(contracts.MessagePageLimit+1), "invalid-request"},
		{"limit not a number", "/v1/state/messages?sessionId=s_00&limit=abc", "invalid-request"},
		{"anchor without limit", "/v1/state/messages?sessionId=s_00&after=m_00_001", "invalid-request"},
	} {
		recorder := host.call(ScopeRead, http.MethodGet, test.path, "")
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s answered %d, want 400: %s", test.name, recorder.Code, recorder.Body.String())
		}
		if body := decodeBody[ProtocolError](t, recorder); body.Error != test.code {
			t.Fatalf("%s answered error %q, want %q", test.name, body.Error, test.code)
		} else if body.Message == "" {
			t.Fatalf("%s refusal carries no message", test.name)
		}
	}
	// 不给 limit 时仍是原来的整域读取形状，分页不改变旧语义。
	recorder := host.call(ScopeRead, http.MethodGet, "/v1/state/messages?sessionId=s_00", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("whole-domain read answered %d", recorder.Code)
	}
	reply := decodeBody[contracts.DomainValueReply](t, recorder)
	if reply.Domain != "messages" || len(reply.Value) == 0 {
		t.Fatalf("whole-domain reply = %+v", reply)
	}
}

// 单条正文可以超过普通页上限，但仍必须能被真实服务端和客户端往返读取，
// 并通过 nextAfter 继续取得下一条消息。
func TestProtocolV2ClientReadsOversizedSingleMessageAndAdvancesAnchor(t *testing.T) {
	t.Parallel()
	core := newProtocolV2Core(1, 2, 1)
	core.snapshot.Messages["s_00"][0].Blocks[0].Text = strings.Repeat("x", contracts.MessagePageBytes+8192)
	messages := core.snapshot.Messages["s_00"]
	expected, err := contracts.MessagePageOf(messages, "", 1, "s_00", core.snapshot.Revision, core.sequence)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) <= contracts.MessagePageBytes+4096 {
		t.Fatalf("oversized page body = %d bytes, want more than old client limit %d", len(encoded), contracts.MessagePageBytes+4096)
	}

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

	first, err := client.Messages(t.Context(), "s_00", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Messages) != 1 || first.Messages[0].ID != "m_00_001" ||
		len(first.Messages[0].Blocks[0].Text) <= contracts.MessagePageBytes+4096 ||
		!first.HasMore || first.NextAfter != "m_00_001" {
		t.Fatalf("first oversized page = %+v", first)
	}
	second, err := client.Messages(t.Context(), "s_00", 1, first.NextAfter)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Messages) != 1 || second.Messages[0].ID != "m_00_002" || second.HasMore || second.NextAfter != "m_00_002" {
		t.Fatalf("page after oversized message = %+v", second)
	}
}

// 客户端往返：真实 handler + Client 取外壳、按 nextAfter 续接正文，
// 且外壳不进镜像（它是首屏，不是状态）。
func TestProtocolV2ClientRoundTrip(t *testing.T) {
	t.Parallel()
	core := newProtocolV2Core(12, 40, 400)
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

	shell, err := client.Shell(t.Context())
	if err != nil {
		t.Fatalf("client shell failed: %v", err)
	}
	if len(shell.Sessions) != 12 || !shell.TailTruncated || shell.Tail < 1 {
		t.Fatalf("client shell = %d sessions, tail %d, truncated %v",
			len(shell.Sessions), shell.Tail, shell.TailTruncated)
	}
	if revision := client.SnapshotRevision(); revision != 0 {
		t.Fatalf("the shell replaced the client's mirror with revision %d", revision)
	}

	// 首屏之后按页取更早的正文：这里从锚点续接，验证"分页可续接"的客户端一侧。
	first, err := client.Messages(t.Context(), "s_00", 15, "")
	if err != nil {
		t.Fatalf("first page failed: %v", err)
	}
	if len(first.Messages) != 15 || !first.HasMore || first.Total != 40 {
		t.Fatalf("first page = %d messages, hasMore %v, total %d",
			len(first.Messages), first.HasMore, first.Total)
	}
	second, err := client.Messages(t.Context(), "s_00", 15, first.NextAfter)
	if err != nil {
		t.Fatalf("second page failed: %v", err)
	}
	if len(second.Messages) != 15 || second.After != first.NextAfter {
		t.Fatalf("second page = %d messages, after=%q", len(second.Messages), second.After)
	}
	if second.Messages[0].ID == first.Messages[len(first.Messages)-1].ID {
		t.Fatal("the two pages overlap")
	}
	if _, err := client.Messages(t.Context(), "s_00", 15, "m_missing"); err == nil {
		t.Fatal("an unknown anchor was accepted by the client path")
	} else if !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("unknown anchor answered %v, want HTTP 400", err)
	}

	// 完整快照仍然可用，并且会替换镜像：外壳与完整快照是两种表示，不互相顶替。
	// 空作用的快照按投影契约不带正文（这正是外壳自己派生作用域的原因），
	// 带会话作用域的快照才是完整正文。
	summary, err := client.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("full snapshot failed: %v", err)
	}
	if len(summary.Sessions) != 12 || client.SnapshotRevision() != 901 {
		t.Fatalf("full snapshot = %d sessions, mirror revision %d", len(summary.Sessions), client.SnapshotRevision())
	}
	if len(summary.Messages) != 0 {
		t.Fatalf("an unscoped snapshot carried %d conversations of bodies", len(summary.Messages))
	}
	full, err := client.Snapshot(t.Context(), "s_00")
	if err != nil {
		t.Fatalf("scoped snapshot failed: %v", err)
	}
	if len(full.Messages["s_00"]) != 40 {
		t.Fatalf("the scoped snapshot carries %d messages, want all 40", len(full.Messages["s_00"]))
	}
}

func gzipBytes(body []byte) (int, error) {
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write(body); err != nil {
		return 0, err
	}
	if err := writer.Close(); err != nil {
		return 0, err
	}
	return buffer.Len(), nil
}
