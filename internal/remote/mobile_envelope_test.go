package remote

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"gcode/internal/contracts"
)

// 这条测试锁定移动端的请求形状：客户端发的是 {commandId, command}，不传 expectedRevision。
// 宿主必须接受这个信封，否则移动端第一步发消息就会 400。
func TestCommandEnvelopeAcceptsTheMobileClientShape(t *testing.T) {
	devices, token := testPairedDevices(t, ScopeControl)
	core := &commandSink{}
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()

	body := `{"commandId":"mobile-1","command":{"kind":"message.send","send":{"text":"hello","requestId":"r1"}}}`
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
}

// 移动端信封测试只关心"命令到达核心几次"，用可计数 fake 而不是真引擎。
type commandSink struct {
	contracts.Service
	mu       sync.Mutex
	executed []contracts.Command
}

func (c *commandSink) Execute(_ context.Context, command contracts.Command) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.executed = append(c.executed, command)
	return nil
}
