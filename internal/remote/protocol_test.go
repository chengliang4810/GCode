package remote

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/remote/wire"
)

func protocolData(sessions, messagesPerSession, textBytes int) contracts.Snapshot {
	data := contracts.Snapshot{
		Revision:      901,
		Messages:      map[string][]contracts.Message{},
		SessionGroups: []contracts.SessionGroup{{ID: "group-research", Title: "Research", Order: 1}},
	}
	for index := 0; index < sessions; index++ {
		id := fmt.Sprintf("session000%02d", index)
		data.Sessions = append(data.Sessions, contracts.Session{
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
					Text: fmt.Sprintf("第 %d 条正文：%s", position+1, strings.Repeat(fmt.Sprintf("w%d ", position), max(textBytes/4, 1))),
				}},
			}
		}
		if messagesPerSession > 0 {
			data.Messages[id] = messages
		}
	}
	return data
}

func serveProtocolData(t *testing.T, data contracts.Snapshot) *authzHost {
	t.Helper()
	return serveTestHost(t, openSnapshotHost(t, data))
}

func TestProtocolShellSequenceCannotSkipConcurrentChanges(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sessions int
		query    string
	}{
		{"empty host", 0, ""},
		{"implicit scope", 1, ""},
		{"explicit scope", 1, "&sessionId=session00000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := openSnapshotHost(t, protocolData(tc.sessions, 1, 16))
			host := serveTestHost(t, core)
			base := testStatus(t, core)
			for i := range 6 {
				done := make(chan error, 1)
				go func() {
					done <- core.CreateGroup(t.Context(), contracts.CreateGroup{Text: fmt.Sprintf("group %d", i)})
				}()
				recorder := host.call(hostauth.Read, http.MethodGet, "/v1/snapshot?shell=1"+tc.query, "")
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				if recorder.Code != http.StatusOK {
					t.Fatalf("shell answered %d: %s", recorder.Code, recorder.Body.String())
				}
				shell := decodeBody[wire.ShellSnapshot](t, recorder)
				if shell.Sequence < base.Sequence || shell.Revision < base.Revision || shell.Sequence-base.Sequence > shell.Revision-base.Revision {
					t.Fatalf("sequence %d not covered by revision %d (base %+v)", shell.Sequence, shell.Revision, base)
				}
				base = testStatus(t, core)
			}
			if base.Sequence == 0 {
				t.Fatal("concurrent writes did not advance the cursor")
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

func TestProtocolHandshakeReportsCurrentVersion(t *testing.T) {
	t.Parallel()
	host := serveProtocolData(t, protocolData(12, 0, 0))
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
	if body.Protocol.Current != ProtocolVersion || body.Protocol.Min != ProtocolVersion {
		t.Fatalf("protocol = %+v, want current=min=%d", body.Protocol, ProtocolVersion)
	}
	if body.Limits.ScopeSessions != maxSessionScopeIDs || body.Limits.CommandBytes != maxCommandBytes {
		t.Fatalf("limits = %+v", body.Limits)
	}
	if recorder.Body.Len() > HandshakeBudget {
		t.Fatalf("handshake body = %d B, budget %d", recorder.Body.Len(), HandshakeBudget)
	}
}

func TestProtocolRejectsOtherVersionsBeforeDispatch(t *testing.T) {
	t.Parallel()
	host := serveProtocolData(t, protocolData(2, 4, 32))
	protected := []struct {
		method, path, body string
		reachable          bool
	}{
		{method: http.MethodGet, path: "/v1/health", reachable: true},
		{method: http.MethodGet, path: "/v1/devices", reachable: true},
		{method: http.MethodGet, path: "/v1/snapshot", reachable: true},
		{method: http.MethodGet, path: "/v1/snapshot?shell=1", reachable: true},
		{method: http.MethodGet, path: "/v1/state/sessions", reachable: true},
		{method: http.MethodGet, path: "/v1/state/messages?sessionId=session00000&limit=2", reachable: true},
		{method: http.MethodPost, path: "/v1/commands",
			body: `{"commandId":"c_1","command":{"kind":"settings.update"}}`},
	}
	for _, route := range protected {
		for _, test := range []struct {
			name     string
			versions []string
			got      int
		}{
			{"missing header", nil, 0},
			{"invalid header", []string{"3.0"}, 0},
			{"duplicate header", []string{strconv.Itoa(ProtocolVersion), "2"}, 0},
			{"stale version 1", []string{"1"}, 1},
			{"stale version 2", []string{"2"}, 2},
			{"stale version 3", []string{"3"}, 3},
			{"unknown version", []string{strconv.Itoa(ProtocolVersion + 1)}, ProtocolVersion + 1},
		} {
			request := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
			if route.body != "" {
				request.Header.Set("Content-Type", "application/json")
			}
			request.Header.Set("Authorization", "Bearer "+host.tokens[hostauth.Admin])
			for _, v := range test.versions {
				request.Header.Add(ProtocolHeader, v)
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
			if len(body.Accept) != 1 || body.Accept[0] != ProtocolVersion {
				t.Fatalf("%s %s: accept = %v, want [%d]", route.method, route.path, body.Accept, ProtocolVersion)
			}
			if body.Got != test.got {
				t.Fatalf("%s %s: got = %d, want %d", route.method, route.path, body.Got, test.got)
			}
			if body.Message == "" {
				t.Fatalf("%s %s: 426 carries no actionable message", route.method, route.path)
			}
		}
		if route.reachable {
			if recorder := host.call(hostauth.Admin, route.method, route.path, route.body); recorder.Code == http.StatusUpgradeRequired {
				t.Fatalf("%s %s refused the current version", route.method, route.path)
			}
		}
	}
	if recorder := host.callWith("", http.MethodGet, "/v1/handshake", "", false); recorder.Code != http.StatusOK {
		t.Fatalf("handshake without a version answered %d", recorder.Code)
	}
	if got := host.call(hostauth.Admin, http.MethodGet, "/v1/health", "").Header().Get(ProtocolHeader); got != strconv.Itoa(ProtocolVersion) {
		t.Fatalf("response protocol header = %q, want %d", got, ProtocolVersion)
	}
}

func TestProtocolShellStaysWithinBudgetAndReportsTruncatedTail(t *testing.T) {
	t.Parallel()
	host := serveProtocolData(t, protocolData(12, 40, 400))
	recorder := host.call(hostauth.Read, http.MethodGet, "/v1/snapshot?shell=1", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("shell answered %d: %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Body.Len() > wire.ShellSnapshotBytes {
		t.Fatalf("shell = %d B, budget %d", recorder.Body.Len(), wire.ShellSnapshotBytes)
	}
	shell := decodeBody[wire.ShellSnapshot](t, recorder)
	if len(shell.Sessions) != 12 {
		t.Fatalf("shell carries %d sessions, want all 12", len(shell.Sessions))
	}
	if !shell.TailTruncated {
		t.Fatalf("a 12×40×400 B transcript fit %d tails inside %d B", shell.Tail, wire.ShellSnapshotBytes)
	}
	if shell.Tail < 1 || shell.Tail >= wire.ShellTailMessages {
		t.Fatalf("tail = %d, want 1…%d after trimming", shell.Tail, wire.ShellTailMessages-1)
	}
	for id, messages := range shell.Messages {
		if len(messages) != shell.Tail {
			t.Fatalf("%s carries %d tail messages, the shell reports tail=%d", id, len(messages), shell.Tail)
		}
		last := fmt.Sprintf("m_%s_040", strings.TrimPrefix(id, "session000"))
		if messages[len(messages)-1].ID != last {
			t.Fatalf("%s tail ends at %s, want the newest %s", id, messages[len(messages)-1].ID, last)
		}
	}
	if shell.Revision != testStatus(t, host.core).Revision || shell.Sequence != testStatus(t, host.core).Sequence {
		t.Fatalf("shell counters = rev %d seq %d", shell.Revision, shell.Sequence)
	}
	for _, domain := range []string{"sessions", "sessionGroups", "messages"} {
		for _, lazy := range shell.Lazy {
			if lazy == domain {
				t.Fatalf("lazy lists %q, which the shell already carries", domain)
			}
		}
	}
	if len(shell.Lazy) != len(contracts.AllDomains)-3 {
		t.Fatalf("lazy lists %d domains, want %d", len(shell.Lazy), len(contracts.AllDomains)-3)
	}
	for _, domain := range shell.Lazy {
		if recorder := host.call(hostauth.Read, http.MethodGet, domainStatePath(contracts.Domain(domain)), ""); recorder.Code != http.StatusOK {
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

func TestProtocolShellKeepsShortTranscriptsWhole(t *testing.T) {
	t.Parallel()
	host := serveProtocolData(t, protocolData(12, 2, 16))
	recorder := host.call(hostauth.Read, http.MethodGet, "/v1/snapshot?shell=1", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("shell answered %d: %s", recorder.Code, recorder.Body.String())
	}
	shell := decodeBody[wire.ShellSnapshot](t, recorder)
	if shell.TailTruncated {
		t.Fatalf("nothing was trimmed but tailTruncated is set (tail=%d)", shell.Tail)
	}
	if shell.Tail != wire.ShellTailMessages {
		t.Fatalf("tail = %d, want the full %d", shell.Tail, wire.ShellTailMessages)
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

func TestProtocolShellOverBudgetIsRefused(t *testing.T) {
	t.Parallel()
	data := protocolData(12, 0, 0)
	for index := range data.Sessions {
		data.Sessions[index].Goal = &contracts.SessionGoal{
			ID: fmt.Sprintf("g_%02d", index), Objective: strings.Repeat("目标正文 ", 400),
		}
	}
	host := serveProtocolData(t, data)
	recorder := host.call(hostauth.Read, http.MethodGet, "/v1/snapshot?shell=1", "")
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("an over-budget shell answered %d, want 500: %s", recorder.Code, recorder.Body.String())
	}
	body := decodeBody[ProtocolError](t, recorder)
	if body.Error != "shell-over-budget" || body.Message == "" {
		t.Fatalf("over-budget refusal = %+v", body)
	}
	if recorder := host.call(hostauth.Read, http.MethodGet, "/v1/snapshot", ""); recorder.Code != http.StatusOK {
		t.Fatalf("the full snapshot answered %d after the shell refusal", recorder.Code)
	}
}

func TestProtocolShellSelectorRejectsOtherValues(t *testing.T) {
	t.Parallel()
	host := serveProtocolData(t, protocolData(2, 2, 16))
	recorder := host.call(hostauth.Read, http.MethodGet, "/v1/snapshot?shell=0", "")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("shell=0 answered %d, want 400", recorder.Code)
	}
	if body := decodeBody[ProtocolError](t, recorder); body.Error != "invalid-request" || body.Message == "" {
		t.Fatalf("shell=0 refusal = %+v", body)
	}
}

func TestProtocolMessagePagesContinueFromAnchor(t *testing.T) {
	t.Parallel()
	data := protocolData(2, 50, 64)
	host := serveProtocolData(t, data)
	var collected []string
	after := ""
	pages := 0
	for {
		path := "/v1/state/messages?sessionId=session00000&limit=20"
		if after != "" {
			path += "&after=" + after
		}
		recorder := host.call(hostauth.Read, http.MethodGet, path, "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("page %d answered %d: %s", pages, recorder.Code, recorder.Body.String())
		}
		page := decodeBody[wire.MessagePage](t, recorder)
		pages++
		if page.SessionID != "session00000" || page.Revision != testStatus(t, host.core).Revision || page.Sequence != testStatus(t, host.core).Sequence {
			t.Fatalf("page %d states %+v", pages, page)
		}
		if page.After != after {
			t.Fatalf("page %d echoes after=%q, want %q", pages, page.After, after)
		}
		if page.Total != 50 {
			t.Fatalf("page %d total = %d, want 50", pages, page.Total)
		}
		for _, message := range page.Messages {
			if message.SessionID != "session00000" {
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

}

func TestProtocolMessagePageRefusesBadRequests(t *testing.T) {
	t.Parallel()
	host := serveProtocolData(t, protocolData(2, 5, 32))
	for _, test := range []struct {
		name string
		path string
		code string
	}{
		{"unknown anchor", "/v1/state/messages?sessionId=session00000&limit=2&after=m_missing", "message-anchor-unknown"},
		{"no session", "/v1/state/messages?limit=2", "invalid-request"},
		{"two sessions", "/v1/state/messages?sessionId=session00000&sessionId=session00001&limit=2", "invalid-request"},
		{"zero limit", "/v1/state/messages?sessionId=session00000&limit=0", "invalid-request"},
		{"limit too large", "/v1/state/messages?sessionId=session00000&limit=" + strconv.Itoa(wire.MessagePageLimit+1), "invalid-request"},
		{"limit not a number", "/v1/state/messages?sessionId=session00000&limit=abc", "invalid-request"},
		{"anchor without limit", "/v1/state/messages?sessionId=session00000&after=m_00_001", "invalid-request"},
	} {
		recorder := host.call(hostauth.Read, http.MethodGet, test.path, "")
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s answered %d, want 400: %s", test.name, recorder.Code, recorder.Body.String())
		}
		if body := decodeBody[ProtocolError](t, recorder); body.Error != test.code {
			t.Fatalf("%s answered error %q, want %q", test.name, body.Error, test.code)
		} else if body.Message == "" {
			t.Fatalf("%s refusal carries no message", test.name)
		}
	}
	recorder := host.call(hostauth.Read, http.MethodGet, "/v1/state/messages?sessionId=session00000", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("whole-domain read answered %d", recorder.Code)
	}
	reply := decodeBody[wire.DomainValueReply](t, recorder)
	if reply.Domain != "messages" || len(reply.Value) == 0 {
		t.Fatalf("whole-domain reply = %+v", reply)
	}
}

func TestProtocolClientReadsOversizedSingleMessageAndAdvancesAnchor(t *testing.T) {
	t.Parallel()
	data := protocolData(1, 2, 1)
	data.Messages["session00000"][0].Blocks[0].Text = strings.Repeat("x", wire.MessagePageBytes+8192)
	messages := data.Messages["session00000"]
	expected, err := wire.MessagePageOf(messages, "", 1, "session00000", data.Revision, 0)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) <= wire.MessagePageBytes+4096 {
		t.Fatalf("oversized page body = %d bytes, want more than old client limit %d", len(encoded), wire.MessagePageBytes+4096)
	}

	devices, token := testPairedDevices(t, hostauth.Read)
	handler, err := (Server{Core: openSnapshotHost(t, data), Devices: devices}).Handler()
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

	first, err := client.Messages(t.Context(), "session00000", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Messages) != 1 || first.Messages[0].ID != "m_00_001" ||
		len(first.Messages[0].Blocks[0].Text) <= wire.MessagePageBytes+4096 ||
		!first.HasMore || first.NextAfter != "m_00_001" {
		t.Fatalf("first oversized page = %+v", first)
	}
	second, err := client.Messages(t.Context(), "session00000", 1, first.NextAfter)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Messages) != 1 || second.Messages[0].ID != "m_00_002" || second.HasMore || second.NextAfter != "m_00_002" {
		t.Fatalf("page after oversized message = %+v", second)
	}
}

func TestProtocolClientRoundTrip(t *testing.T) {
	t.Parallel()
	data := protocolData(12, 40, 400)
	devices, token := testPairedDevices(t, hostauth.Read)
	handler, err := (Server{Core: openSnapshotHost(t, data), Devices: devices}).Handler()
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

	first, err := client.Messages(t.Context(), "session00000", 15, "")
	if err != nil {
		t.Fatalf("first page failed: %v", err)
	}
	if len(first.Messages) != 15 || !first.HasMore || first.Total != 40 {
		t.Fatalf("first page = %d messages, hasMore %v, total %d",
			len(first.Messages), first.HasMore, first.Total)
	}
	second, err := client.Messages(t.Context(), "session00000", 15, first.NextAfter)
	if err != nil {
		t.Fatalf("second page failed: %v", err)
	}
	if len(second.Messages) != 15 || second.After != first.NextAfter {
		t.Fatalf("second page = %d messages, after=%q", len(second.Messages), second.After)
	}
	if second.Messages[0].ID == first.Messages[len(first.Messages)-1].ID {
		t.Fatal("the two pages overlap")
	}
	if _, err := client.Messages(t.Context(), "session00000", 15, "m_missing"); err == nil {
		t.Fatal("an unknown anchor was accepted by the client path")
	} else if !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("unknown anchor answered %v, want HTTP 400", err)
	}

	summary, err := client.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("full snapshot failed: %v", err)
	}
	if len(summary.Sessions) != 12 || client.SnapshotRevision() != data.Revision {
		t.Fatalf("full snapshot = %d sessions, mirror revision %d", len(summary.Sessions), client.SnapshotRevision())
	}
	if len(summary.Messages) != 0 {
		t.Fatalf("an unscoped snapshot carried %d conversations of bodies", len(summary.Messages))
	}
	full, err := client.Snapshot(t.Context(), "session00000")
	if err != nil {
		t.Fatalf("scoped snapshot failed: %v", err)
	}
	if len(full.Messages["session00000"]) != 40 {
		t.Fatalf("the scoped snapshot carries %d messages, want all 40", len(full.Messages["session00000"]))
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
