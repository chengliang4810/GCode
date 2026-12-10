package hostrelay

// 配对流在宿主这一半的边界：新设备能经中继把配对码换成令牌，但同一条流上
// 除 POST /v1/pair 之外一律 403。中继那一半（无令牌入口、每宿主一条、来源
// 限速）在 internal/relay 的测试里；这里跑的是生产代码的 relayListener 与
// pairOnly，而不是另一套玩具实现。

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"gcode/internal/relay"
	"gcode/internal/remote"
)

// startPairingHost 把一个真实宿主挂到中继上，并返回新设备可用的配对码。
// 空设备表的第一个码是 admin 引导码，正是 `--pair` 给首台设备的那种。
func startPairingHost(t *testing.T, h *relayHarness) (string, *remote.Devices) {
	t.Helper()
	devices, err := remote.OpenDevices(filepath.Join(t.TempDir(), "backend"))
	if err != nil {
		t.Fatalf("open backend devices: %v", err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatalf("bootstrap pairing code: %v", err)
	}
	backend := remote.Server{Core: stubCore{}, Devices: devices, Meta: remote.HostMeta{ID: h.hostID, StartedAt: time.Now(), TLS: true}, BootID: "boot"}
	handler, err := backend.Handler()
	if err != nil {
		t.Fatalf("backend handler: %v", err)
	}
	startBridge(t, h, &http.Server{Handler: handler}, tunnelCertificate(t))
	return code, devices
}

// openPairStream 走新设备那一半：无令牌拨中继的配对路由，在流内完成宿主
// 的 TLS，返回可写原始 HTTP 的字节流。
func openPairStream(t *testing.T, h *relayHarness) net.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	connection, err := relay.DialPair(ctx, h.baseURL, h.hostID, relay.DialOptions{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("dial the relay's pairing route: %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	stream, err := connection.OpenStream()
	if err != nil {
		t.Fatalf("open the pairing stream: %v", err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	secure := tls.Client(stream, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}})
	if err := secure.HandshakeContext(ctx); err != nil {
		t.Fatalf("TLS handshake inside the pairing stream: %v", err)
	}
	return secure
}

// exchangeOnPairStream writes one raw HTTP request and returns the parsed answer.
// The stream serves one request, so every helper call opens its own stream.
func exchangeOnPairStream(t *testing.T, h *relayHarness, request string) (*http.Response, []byte) {
	t.Helper()
	stream := openPairStream(t, h)
	if _, err := io.WriteString(stream, request); err != nil {
		t.Fatalf("write the request on the pairing stream: %v", err)
	}
	response, err := http.ReadResponse(bufio.NewReader(stream), nil)
	if err != nil {
		t.Fatalf("read the answer on the pairing stream: %v", err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 8<<10))
	return response, body
}

// pairRequest builds the one request the pairing stream accepts.
func pairRequest(hostID, code, deviceName string) string {
	body, _ := json.Marshal(struct {
		Code       string `json:"code"`
		DeviceName string `json:"deviceName"`
	}{code, deviceName})
	return "POST /v1/pair HTTP/1.1\r\n" +
		"Host: " + hostID + "\r\n" +
		"Content-Type: application/json\r\n" +
		"Content-Length: " + strconv.Itoa(len(body)) + "\r\n" +
		"Connection: close\r\n\r\n" + string(body)
}

// TestPairingThroughTheRelayIssuesADeviceToken 是这条路的端到端证据：没有
// 任何设备令牌的请求经中继到达宿主，用宿主自己的配对码换回一个令牌，令牌
// 随即在宿主设备表里生效。
func TestPairingThroughTheRelayIssuesADeviceToken(t *testing.T) {
	h := newRelayHarness(t)
	code, devices := startPairingHost(t, h)

	response, answer := exchangeOnPairStream(t, h, pairRequest(h.hostID, code, "relay-paired-phone"))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("POST /v1/pair on the pairing stream = %d: %s", response.StatusCode, answer)
	}
	var paired struct {
		Device remote.Device `json:"device"`
		Token  string        `json:"token"`
	}
	if err := json.Unmarshal(answer, &paired); err != nil {
		t.Fatalf("decode the pairing answer: %v", err)
	}
	if paired.Token == "" || paired.Device.ID == "" {
		t.Fatalf("the pairing answer is incomplete: %s", answer)
	}
	if paired.Device.Scope != remote.ScopeAdmin {
		t.Fatalf("the bootstrap code paired a %q device, want admin", paired.Device.Scope)
	}
	if _, err := devices.Authorize(paired.Token); err != nil {
		t.Fatalf("the host does not accept the token it just issued: %v", err)
	}
}

// TestPairingStreamRefusesEveryOtherRoute 是这条未认证通道的护栏：同一流上
// 想读快照、握手或列设备，都只能得到 403。没有令牌的设备在宿主上能做的事
// 只有一件——兑现配对码。
func TestPairingStreamRefusesEveryOtherRoute(t *testing.T) {
	requests := map[string]string{
		"handshake": "GET /v1/handshake HTTP/1.1\r\nHost: relaytest\r\nConnection: close\r\n\r\n",
		"snapshot":  "GET /v1/snapshot HTTP/1.1\r\nHost: relaytest\r\nConnection: close\r\n\r\n",
		"devices":   "GET /v1/devices HTTP/1.1\r\nHost: relaytest\r\nConnection: close\r\n\r\n",
		"get pair":  "GET /v1/pair HTTP/1.1\r\nHost: relaytest\r\nConnection: close\r\n\r\n",
	}
	for name, request := range requests {
		// The relay can still be closing a prior stream when its HTTP response arrives.
		h := newRelayHarness(t)
		startPairingHost(t, h)
		response, answer := exchangeOnPairStream(t, h, request)
		if response.StatusCode != http.StatusForbidden {
			t.Fatalf("%s on the pairing stream = %d: %s", name, response.StatusCode, answer)
		}
		var refusal struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(answer, &refusal); err != nil || refusal.Error.Code != "pairing-only" {
			t.Fatalf("%s was refused without the pairing-only code: %s", name, answer)
		}
	}
}

// TestPairingStreamRefusesAWrongCode：通道放行了，权威仍在宿主——错码照旧
// 401，且不产生任何设备记录。
func TestPairingStreamRefusesAWrongCode(t *testing.T) {
	h := newRelayHarness(t)
	_, devices := startPairingHost(t, h)

	response, answer := exchangeOnPairStream(t, h, pairRequest(h.hostID, "AAAAAAAA", "relay-wrong-code"))
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a wrong code answered %d, want 401: %s", response.StatusCode, answer)
	}
	if len(devices.List()) != 0 {
		t.Fatalf("a wrong code paired a device: %+v", devices.List())
	}
}
