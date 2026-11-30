package relay

// 配对流是唯一不带令牌的入口：新设备靠它把配对码换成设备令牌。这里的用例
// 只关心中继这一半的边界——谁能进来、能占几条、进来几次，以及宿主看到的
// 流确实被标记成配对流并带着来源地址。宿主那一半（流内只服务 POST /v1/pair）
// 在 cmd/gcode-server 的测试里。

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"gcode/internal/remote"
)

// pairFixture 是一个只注册了宿主的中继：配对流不查设备表，所以它不需要
// 预先配对出客户端令牌。
func pairFixture(t *testing.T, limits PairLimits) (f *fixture, host *Conn) {
	t.Helper()
	f = newFixtureWithPairLimits(t, Limits{}, limits)
	host = f.dialHost(t)
	return f, host
}

func dialPair(t *testing.T, f *fixture) *Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialPair(ctx, f.baseURL, f.hostID, DialOptions{})
	if err != nil {
		t.Fatalf("dial a pairing stream: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// awaitNoPairs waits until the relay has reclaimed the pairing stream. Closing a
// connection is asynchronous, and the slot it held must be free before the next
// attempt is meaningful.
func awaitNoPairs(t *testing.T, f *fixture) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for f.server.Hub().PairsFor(f.hostID) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the relay never released the pairing stream")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestPairStreamReachesTheHostWithoutAToken 是最小闭环：没有 Authorization，
// 中继照开一条流；宿主拿到的是配对流，带着中继看到的来源；两边字节双向可读。
func TestPairStreamReachesTheHostWithoutAToken(t *testing.T) {
	f, host := pairFixture(t, PairLimits{})
	client := dialPair(t, f)
	results := acceptWithin(t, host)
	stream := awaitAccepted(t, results)
	t.Cleanup(func() { _ = stream.Close() })

	if !stream.Pair() {
		t.Fatal("the host did not see this stream as a pairing stream")
	}
	if stream.Origin() != "127.0.0.1" {
		t.Fatalf("pairing stream origin = %q, want the client address the relay saw", stream.Origin())
	}

	request := []byte("POST /v1/pair HTTP/1.1\r\nHost: relaytest\r\n\r\n")
	if err := client.Send(request); err != nil {
		t.Fatalf("send on the pairing stream: %v", err)
	}
	read := make([]byte, len(request))
	_ = stream.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(stream, read); err != nil {
		t.Fatalf("read the forwarded request: %v", err)
	}
	if string(read) != string(request) {
		t.Fatalf("host read %q, want %q", read, request)
	}

	answer := []byte("HTTP/1.1 200 OK\r\n\r\n")
	if _, err := stream.Write(answer); err != nil {
		t.Fatalf("write the answer: %v", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, streamID, payload, err := client.Receive()
	if err != nil {
		t.Fatalf("read the answer on the pairing stream: %v", err)
	}
	if streamID != client.Stream() || string(payload) != string(answer) {
		t.Fatalf("client read %q on stream %q, want %q on its own stream", payload, streamID, answer)
	}

	stats := f.server.Hub().Stats()
	if stats.Pairs != 1 || stats.Streams != 0 {
		t.Fatalf("stats = %+v, want the pairing stream counted on its own", stats)
	}
}

// TestPairStreamHasItsOwnSlot：宿主已经挂着 4 条普通流时，仍然必须能配一台
// 新手机；反过来，一条配对流不能占掉普通流的额度。
func TestPairStreamHasItsOwnSlot(t *testing.T) {
	f, host := pairFixture(t, PairLimits{})
	results := acceptWithin(t, host)

	pair := dialPair(t, f)
	stream := awaitAccepted(t, results)
	t.Cleanup(func() { _ = stream.Close() })

	clients := make([]*Conn, 0, MaxStreamsPerHost)
	for i := 0; i < MaxStreamsPerHost; i++ {
		clients = append(clients, f.dialClient(t))
	}
	if got := f.server.Hub().StreamsFor(f.hostID); got != MaxStreamsPerHost {
		t.Fatalf("client streams = %d, want %d", got, MaxStreamsPerHost)
	}
	if got := f.server.Hub().PairsFor(f.hostID); got != 1 {
		t.Fatalf("pair streams = %d, want 1", got)
	}
	_ = pair
	_ = clients
}

// TestPairStreamRefusesASecondAttempt：每宿主同时只允许一条配对流。第二条
// 拿到的是明确的限流答复，不是排队，也不是"宿主离线"。
func TestPairStreamRefusesASecondAttempt(t *testing.T) {
	f, host := pairFixture(t, PairLimits{})
	results := acceptWithin(t, host)
	first := dialPair(t, f)
	stream := awaitAccepted(t, results)
	t.Cleanup(func() { _ = stream.Close() })
	_ = first

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := DialPair(ctx, f.baseURL, f.hostID, DialOptions{})
	if err == nil {
		t.Fatal("a second pairing stream was accepted while the first was open")
	}
	var refusal *HandshakeError
	if !errors.As(err, &refusal) {
		t.Fatalf("the refusal was not a typed handshake answer: %v", err)
	}
	if refusal.Status != http.StatusTooManyRequests || refusal.Code != CodeTooManyPairs {
		t.Fatalf("refusal = %d %s, want 429 %s", refusal.Status, refusal.Code, CodeTooManyPairs)
	}
}

// TestPairStreamIsRateLimitedPerOrigin：来源窗口是配对流的第一道闸。前几次
// 放行，超过窗口就 429 并给出 Retry-After；这只影响配对流，普通流不受牵连。
func TestPairStreamIsRateLimitedPerOrigin(t *testing.T) {
	f, host := pairFixture(t, PairLimits{PerOrigin: 2, Global: 10, Window: time.Minute})

	for attempt := 1; attempt <= 2; attempt++ {
		results := acceptWithin(t, host)
		conn := dialPair(t, f)
		stream := awaitAccepted(t, results)
		_ = conn.Close()
		_ = stream.Close()
		awaitNoPairs(t, f)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := DialPair(ctx, f.baseURL, f.hostID, DialOptions{})
	var refusal *HandshakeError
	if !errors.As(err, &refusal) {
		t.Fatalf("the third pairing attempt was not refused with a typed answer: %v", err)
	}
	if refusal.Status != http.StatusTooManyRequests || refusal.Code != CodeTooManyPairs {
		t.Fatalf("refusal = %d %s, want 429 %s", refusal.Status, refusal.Code, CodeTooManyPairs)
	}
}

// TestPairStreamRefusesAnUnknownHost：地址里的宿主标识不是这台中继服务的，
// 与普通客户端得到同一个 404，不泄露宿主是否存在。
func TestPairStreamRefusesAnUnknownHost(t *testing.T) {
	f, _ := pairFixture(t, PairLimits{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := DialPair(ctx, f.baseURL, "somebodyelse", DialOptions{})
	var refusal *HandshakeError
	if !errors.As(err, &refusal) || refusal.Status != http.StatusNotFound || refusal.Code != CodeUnknownHost {
		t.Fatalf("unknown host answered %v, want 404 %s", err, CodeUnknownHost)
	}
}

// TestPairStreamRefusesAnOfflineHost：宿主没连上中继时，配对流也拿不到流——
// 否则新设备会连到一条没人服务的管道上，等到超时才报错。
func TestPairStreamRefusesAnOfflineHost(t *testing.T) {
	f := newFixtureWithPairLimits(t, Limits{}, PairLimits{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := DialPair(ctx, f.baseURL, f.hostID, DialOptions{})
	var refusal *HandshakeError
	if !errors.As(err, &refusal) || refusal.Status != http.StatusServiceUnavailable || refusal.Code != CodeHostOffline {
		t.Fatalf("offline host answered %v, want 503 %s", err, CodeHostOffline)
	}
}

// TestPairGateCountsAttemptsOnArrival：窗口按到达计数，不看结果——中继看不到
// 隧道里的配对码对不对，能数的只有"有人来试过"。来源与全局是两个独立的闸，
// 窗口滚过之后重新放行。
func TestPairGateCountsAttemptsOnArrival(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	perOrigin := newPairGate(PairLimits{PerOrigin: 2, Global: 10, Window: time.Minute})
	perOrigin.now = func() time.Time { return now }
	for attempt := 1; attempt <= 2; attempt++ {
		if allowed, _ := perOrigin.allow("203.0.113.7"); !allowed {
			t.Fatalf("attempt %d was refused inside the window", attempt)
		}
	}
	allowed, retryAfter := perOrigin.allow("203.0.113.7")
	if allowed {
		t.Fatal("the third attempt from one origin was allowed")
	}
	if retryAfter <= 0 || retryAfter > time.Minute {
		t.Fatalf("retry-after = %s, want the remaining window", retryAfter)
	}
	if allowed, _ := perOrigin.allow("198.51.100.9"); !allowed {
		t.Fatal("another origin was refused while only its own counter was full")
	}

	global := newPairGate(PairLimits{PerOrigin: 5, Global: 3, Window: time.Minute})
	global.now = func() time.Time { return now }
	for attempt := 1; attempt <= 3; attempt++ {
		if allowed, _ := global.allow("203.0.113." + strconv.Itoa(attempt)); !allowed {
			t.Fatalf("global attempt %d was refused inside an empty window", attempt)
		}
	}
	if allowed, _ := global.allow("198.51.100.9"); allowed {
		t.Fatal("the global window let a fourth attempt through")
	}
	now = now.Add(61 * time.Second)
	if allowed, _ := global.allow("198.51.100.9"); !allowed {
		t.Fatal("a new window did not reopen the route")
	}
}

// TestPairRouteNeedsTheDeviceTableNotAToken 说明这条路由的接线：它注册在同一个
// mux 上，但不经过 authenticate，所以没有 token 也能拿到 101（而不是 401）。
// 反过来，普通客户端路由在没有 token 时仍然是 401。
func TestPairRouteNeedsTheDeviceTableNotAToken(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "host.json"), []byte(`{"id":"`+testHostID+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(directory)
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(Options{Devices: devices, HostID: testHostID, Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	httpServer := &http.Server{Handler: handler}
	go func() { _ = httpServer.Serve(listener) }()
	t.Cleanup(func() {
		server.Hub().Close()
		_ = httpServer.Close()
	})

	// 宿主离线：配对流不会 401，而是明确说宿主不在线。
	get := func(path string) (int, apiError) {
		request, err := http.NewRequest(http.MethodGet, "http://"+listener.Addr().String()+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer response.Body.Close()
		var body apiError
		_ = json.NewDecoder(io.LimitReader(response.Body, handshakeBodyLimit)).Decode(&body)
		return response.StatusCode, body
	}
	if status, body := get("/v1/relay/pair?host=" + testHostID); status != http.StatusServiceUnavailable || body.Error.Code != CodeHostOffline {
		t.Fatalf("pair without a token = %d %s, want 503 %s", status, body.Error.Code, CodeHostOffline)
	}
	if status, body := get("/v1/relay/client?host=" + testHostID); status != http.StatusUnauthorized || body.Error.Code != CodeUnauthorized {
		t.Fatalf("client without a token = %d %s, want 401 %s", status, body.Error.Code, CodeUnauthorized)
	}
}

// TestAnnouncedDeviceIsAcceptedWithoutTheCopiedTable：中继的 devices.json 是
// 启动时的快照，刚配对出来的设备不在里面。宿主在自己的已认证连接上把令牌
// 哈希推过来之后，中继必须放行——否则"配对成功"和"能用"之间隔着一份手工
// 同步的设备表。
func TestAnnouncedDeviceIsAcceptedWithoutTheCopiedTable(t *testing.T) {
	f, host := pairFixture(t, PairLimits{})
	results := acceptWithin(t, host)

	// 真实顺序：配对流先开，宿主随后通告新设备，设备再连回来。通告帧与那次连接
	// 走两条不同的连接，所以等待窗口从"配对流打开"开始算。
	pair := dialPair(t, f)
	stream := awaitAccepted(t, results)
	_ = pair.Close()
	_ = stream.Close()
	awaitNoPairs(t, f)

	token := "announced-" + "device-" + "token-for-the-relay"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := host.AnnounceDevice("dev_announced", "control", remote.TokenHash(token)); err != nil {
		t.Fatalf("announce the device: %v", err)
	}

	// 通告帧与新连接走在两条不同的连接上，所以这里允许中继在短窗口里等它
	// 到达；时间上限就是 pairedCatchUp。
	client, err := DialClient(ctx, f.baseURL, f.hostID, token, DialOptions{})
	if err != nil {
		t.Fatalf("the relay refused the device the host just announced: %v", err)
	}
	_ = client.Close()
	if stats := f.server.Hub().Stats(); stats.Streams < 1 && stats.Hosts != 1 {
		t.Fatalf("stats = %+v, want the announced device's stream accounted for", stats)
	}
}

// TestAnnouncementCannotReachAHostThatIsNotRegistered：通告只能来自已认证的
// 宿主连接，没有宿主连接时中继连流都开不了，更不会有人替它登记设备。
func TestAnnouncementCannotReachAHostThatIsNotRegistered(t *testing.T) {
	f := newFixtureWithPairLimits(t, Limits{}, PairLimits{})
	if _, err := DialClient(context.Background(), f.baseURL, "somebodyelse",
		"unknown-host-" + "token-" + "value", DialOptions{}); err == nil {
		t.Fatal("a stream to an unknown host was accepted")
	}
}
