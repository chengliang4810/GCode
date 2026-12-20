package remote

import (
	"bytes"

	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"

	"testing"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

// 这条测试锁定移动端的请求形状：客户端发的是 {commandId, command}，不传 expectedRevision。
// 宿主必须接受这个信封，否则移动端第一步发消息就会 400。
func TestCommandEnvelopeAcceptsTheMobileClientShape(t *testing.T) {
	devices, token := testPairedDevices(t, hostauth.Control)
	core := revisionEngine(t, t.TempDir())
	setupCommandProvider(t, core, false)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()

	body := `{"commandId":"mobile-1","command":{"kind":"message.send","text":"hello","requestId":"r1","modelId":"test/model"}}`
	request, err := http.NewRequest(http.MethodPost, host.URL+"/v1/commands", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted && response.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(response.Body)
		t.Fatalf("the mobile command envelope was rejected: %d %s", response.StatusCode, bytes.TrimSpace(raw))
	}

	// 同一个 commandId 重放命中账本：移动端断线重发不该执行第二次。
	replay, err := http.NewRequest(http.MethodPost, host.URL+"/v1/commands", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	replay.Header.Set("Content-Type", "application/json")
	replay.Header.Set("Authorization", "Bearer "+token)
	replay.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	replayed, err := http.DefaultClient.Do(replay)
	if err != nil {
		t.Fatal(err)
	}
	defer replayed.Body.Close()
	if replayed.StatusCode != http.StatusOK {
		t.Fatalf("a replayed command = %d, want 200 from the ledger", replayed.StatusCode)
	}
	raw, _ := io.ReadAll(replayed.Body)
	if !bytes.Contains(raw, []byte(`"replayed":true`)) {
		t.Fatalf("a replay must be labelled as such: %s", bytes.TrimSpace(raw))
	}

	state, err := core.Snapshot(t.Context())
	if err != nil || len(state.Sessions) != 1 || len(state.Runs) != 1 || state.Runs[0].RequestID != "r1" {
		t.Fatalf("mobile replay: sessions=%d runs=%d err=%v", len(state.Sessions), len(state.Runs), err)
	}
}
