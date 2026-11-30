package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/relay"
	"gcode/internal/remote"
)

// relayHarness 是回环上的一个真中继：它用宿主的设备表认证，行为与部署环境
// 一致，只是地址是本机临时端口。
type relayHarness struct {
	hostID      string
	baseURL     string
	adminToken  string
	clientToken string
	server      *relay.Server
}

func newRelayHarness(t *testing.T) *relayHarness {
	t.Helper()
	directory := t.TempDir()
	const hostID = "relaytest"
	identity := `{"id":"` + hostID + `","name":"Relay harness"}`
	if err := os.WriteFile(filepath.Join(directory, "host.json"), []byte(identity), 0o600); err != nil {
		t.Fatalf("write host.json: %v", err)
	}
	devices, err := remote.OpenDevices(directory)
	if err != nil {
		t.Fatalf("open devices: %v", err)
	}
	bootstrap, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatalf("bootstrap code: %v", err)
	}
	_, adminToken, err := devices.Pair(bootstrap, "relay-host")
	if err != nil {
		t.Fatalf("pair host: %v", err)
	}
	code, _, err := devices.IssueCode()
	if err != nil {
		t.Fatalf("issue client code: %v", err)
	}
	_, clientToken, err := devices.Pair(code, "relay-client")
	if err != nil {
		t.Fatalf("pair client: %v", err)
	}
	server, err := relay.NewServer(relay.Options{
		Directory: directory,
		Devices:   devices,
		Logger:    log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("new relay server: %v", err)
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatalf("relay handler: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	httpServer := &http.Server{Handler: handler}
	go func() { _ = httpServer.Serve(listener) }()
	t.Cleanup(func() {
		server.Hub().Close()
		_ = httpServer.Close()
	})
	return &relayHarness{
		hostID:      hostID,
		baseURL:     "ws://" + listener.Addr().String(),
		adminToken:  adminToken,
		clientToken: clientToken,
		server:      server,
	}
}

// tunnelCertificate 生成一张测试用自签证书，并给出宿主侧要用的 TLS 配置。
func tunnelCertificate(t *testing.T) *tls.Config {
	t.Helper()
	material, err := remote.EnsureSelfSigned(filepath.Join(t.TempDir(), "tls"), []string{"127.0.0.1"})
	if err != nil {
		t.Fatalf("self-signed certificate: %v", err)
	}
	pair, err := tls.LoadX509KeyPair(material.CertificatePath, material.PrivateKeyPath)
	if err != nil {
		t.Fatalf("load key pair: %v", err)
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
}

// startBridge 把宿主接到中继上，等到中继确实登记了这个宿主再返回。
// 它跑的是生产代码里的 relayBridge，只是中继地址指向回环。
func startBridge(t *testing.T, h *relayHarness, server *http.Server, tlsConfig *tls.Config) {
	t.Helper()
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.Handler.ServeHTTP(w, r)
	})
	bridge := &relayBridge{
		server:      server,
		tlsConfig:   tlsConfig,
		pairHandler: wrapped,
	logger:      log.New(io.Discard, "", 0),
		hostID:      h.hostID,
		dial: func(ctx context.Context) (*relay.Conn, error) {
			return relay.DialHost(ctx, h.baseURL, h.hostID, h.adminToken, relay.DialOptions{Timeout: 5 * time.Second})
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = bridge.Run(ctx) }()

	deadline := time.Now().Add(10 * time.Second)
	for !h.server.Hub().HasHost(h.hostID) {
		if time.Now().After(deadline) {
			t.Fatal("the host never registered with the relay")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// handshakeThroughTunnel 走客户端那一侧：拨中继、开流、在流内完成 TLS 握手、
// 发一次 GET /v1/handshake，返回状态码与解析出的主机身份。
func handshakeThroughTunnel(t *testing.T, h *relayHarness) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	connection, err := relay.DialClient(ctx, h.baseURL, h.hostID, h.clientToken, relay.DialOptions{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("dial relay as a client: %v", err)
	}
	defer connection.Close()
	stream, err := connection.OpenStream()
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer stream.Close()

	// 隧道内的 TLS：宿主是服务端，客户端在这里只需要完成握手（自签证书在
	// 测试里跳过验签，生产端用系统根证书 + SNI）。
	secure := tls.Client(stream, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}})
	if err := secure.HandshakeContext(ctx); err != nil {
		t.Fatalf("TLS handshake inside the tunnel: %v", err)
	}
	defer secure.Close()

	request := "GET /v1/handshake HTTP/1.1\r\nHost: " + h.hostID + "\r\nConnection: close\r\n\r\n"
	if _, err := io.WriteString(secure, request); err != nil {
		t.Fatalf("write handshake request: %v", err)
	}
	response, err := http.ReadResponse(bufio.NewReader(secure), nil)
	if err != nil {
		t.Fatalf("read handshake response: %v", err)
	}
	defer response.Body.Close()
	var handshake struct {
		HostID string `json:"hostId"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&handshake); err != nil {
		t.Fatalf("decode handshake: %v", err)
	}
	if !strings.Contains(response.Header.Get("Content-Type"), "json") {
		t.Fatalf("handshake content type = %q, want JSON", response.Header.Get("Content-Type"))
	}
	return response.StatusCode, handshake.HostID
}

// 这是宿主接入中继的端到端证据：注册 → 中继接受一条流 → 隧道内 TLS 握手
// → GET /v1/handshake 返回 200。中继自身只看得到字节。
func TestRelayBridgeServesHandshakeInsideTheTunnel(t *testing.T) {
	h := newRelayHarness(t)
	devices, err := remote.OpenDevices(filepath.Join(t.TempDir(), "backend"))
	if err != nil {
		t.Fatalf("open backend devices: %v", err)
	}
	backend := remote.Server{Core: stubCore{}, Devices: devices, Meta: remote.HostMeta{ID: h.hostID, StartedAt: time.Now(), TLS: true}, BootID: "boot"}
	handler, err := backend.Handler()
	if err != nil {
		t.Fatalf("backend handler: %v", err)
	}
	startBridge(t, h, &http.Server{Handler: handler}, tunnelCertificate(t))

	status, hostID := handshakeThroughTunnel(t, h)
	if status != http.StatusOK {
		t.Fatalf("handshake status = %d, want 200", status)
	}
	if hostID != h.hostID {
		t.Fatalf("handshake hostId = %q, want %q", hostID, h.hostID)
	}
}

// 同一条 http.Server 必须能同时服务本地 TLS 监听和隧道：真实部署里两条
// 路径并存，本地那条只给运维用。单独跑其中一条测不出并发调用 Serve 的问题。
func TestLocalAndTunnelListenersShareOneServer(t *testing.T) {
	h := newRelayHarness(t)
	devices, err := remote.OpenDevices(filepath.Join(t.TempDir(), "backend"))
	if err != nil {
		t.Fatalf("open backend devices: %v", err)
	}
	backend := remote.Server{Core: stubCore{}, Devices: devices, Meta: remote.HostMeta{ID: h.hostID, StartedAt: time.Now(), TLS: true}, BootID: "boot"}
	handler, err := backend.Handler()
	if err != nil {
		t.Fatalf("backend handler: %v", err)
	}
	tlsConfig := tunnelCertificate(t)
	server := &http.Server{Handler: handler}
	t.Cleanup(func() { _ = server.Close() })

	localListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("local listen: %v", err)
	}
	go func() { _ = server.Serve(tls.NewListener(localListener, tlsConfig)) }()

	startBridge(t, h, server, tlsConfig)

	local := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}},
	}
	response, err := local.Get("https://" + localListener.Addr().String() + "/v1/handshake")
	if err != nil {
		t.Fatalf("local handshake: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("local handshake status = %d, want 200", response.StatusCode)
	}

	status, hostID := handshakeThroughTunnel(t, h)
	if status != http.StatusOK || hostID != h.hostID {
		t.Fatalf("tunnel handshake = %d hostId=%q, want 200 %q", status, hostID, h.hostID)
	}
}

// token 只能来自文件：命令行会留在进程列表和 shell 历史里。
func TestReadRelayTokenNeverUsesAnEmptyPath(t *testing.T) {
	if _, err := readRelayToken(""); err == nil {
		t.Fatal("an empty token file path must be refused")
	}
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, []byte("  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readRelayToken(empty); err == nil {
		t.Fatal("an empty token file must be refused")
	}
	written := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(written, []byte("secret-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	token, err := readRelayToken(written)
	if err != nil {
		t.Fatalf("read relay token: %v", err)
	}
	if token != "secret-token" {
		t.Fatalf("token = %q, want the trimmed file contents", token)
	}
}

// 隧道内必须 TLS：没有证书时宁可拒绝启动，也不能让凭据明文穿过中继。
func TestTunnelRefusesToStartWithoutTLS(t *testing.T) {
	directory := t.TempDir()
	certificate, material, err := tunnelTLSConfig("", "", false, directory, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 27655})
	if err != nil {
		t.Fatalf("tunnelTLSConfig without a certificate: %v", err)
	}
	if certificate != nil || material != nil {
		t.Fatal("tunnelTLSConfig invented a certificate")
	}
	if _, _, err := tunnelTLSConfig("/nonexistent.pem", "/nonexistent.key", false, directory, &net.TCPAddr{}); err == nil {
		t.Fatal("a missing certificate file must be reported")
	}
}

// --tls-self-signed 时隧道内也要有一张能用的证书，且与本地监听共用同一份。
func TestTunnelTLSConfigUsesTheSelfSignedCertificate(t *testing.T) {
	directory := t.TempDir()
	address := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 27655}
	config, material, err := tunnelTLSConfig("", "", true, directory, address)
	if err != nil {
		t.Fatalf("self-signed tunnel config: %v", err)
	}
	if config == nil || material == nil {
		t.Fatal("self-signed tunnel config is missing its certificate")
	}
	if len(config.Certificates) != 1 {
		t.Fatalf("tunnel config carries %d certificates, want 1", len(config.Certificates))
	}
	if material.Fingerprint == "" {
		t.Fatal("the self-signed certificate has no fingerprint for pinning")
	}
}

// 重连退避必须收敛到 30 秒，且每次翻倍。
func TestRelayBackoffDoublesUpToTheCeiling(t *testing.T) {
	backoff := relayInitialBackoff
	if backoff != time.Second {
		t.Fatalf("initial backoff = %s, want 1s", backoff)
	}
	for _, want := range []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second} {
		backoff = nextRelayBackoff(backoff)
		if backoff != want {
			t.Fatalf("next backoff = %s, want %s", backoff, want)
		}
	}
}

// 默认的本地监听退到回环：没有 --relay 时必须能在日志里说清"仅本机可访问"。
func TestLoopbackListenerRecognizesTheDefaultAddress(t *testing.T) {
	loopback := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 27655}
	if !loopbackListener(loopback) {
		t.Fatal("127.0.0.1 must count as loopback")
	}
	all := &net.TCPAddr{IP: net.IPv4zero, Port: 27655}
	if loopbackListener(all) {
		t.Fatal("0.0.0.0 must not count as loopback")
	}
	if loopbackListener(nil) {
		t.Fatal("an unknown address must not claim to be loopback")
	}
}

// 中继拨号失败不是致命错误：bridge 要退避重试，而不是让宿主退出。
func TestRelayBridgeRetriesAFailedDial(t *testing.T) {
	attempts := make(chan struct{}, 8)
	bridge := &relayBridge{
		server:    &http.Server{Handler: http.NotFoundHandler()},
		tlsConfig: tunnelCertificate(t),
		logger:    log.New(io.Discard, "", 0),
		hostID:    "relaytest",
		dial: func(context.Context) (*relay.Conn, error) {
			select {
			case attempts <- struct{}{}:
			default:
			}
			return nil, errors.New("relay is down")
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		_ = bridge.Run(ctx)
		close(done)
	}()
	for attempt := 1; attempt <= 2; attempt++ {
		select {
		case <-attempts:
		case <-time.After(4 * time.Second):
			t.Fatalf("dial attempt %d never happened", attempt)
		}
	}
	cancel()
	<-done
}
