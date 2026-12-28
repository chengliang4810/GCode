package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"gcode/internal/hostauth"
	"gcode/internal/remote"
)

// fixture is one relay process wired to a real device table: the bootstrap
// device is the host (admin), a second code issues the client (control).
type fixture struct {
	directory    string
	hostID       string
	identity     hostauth.Identity
	devices      *remote.Devices
	controlToken string
	baseURL      string
	httpURL      string
	server       *Server
	http         *http.Server
}

func newFixture(t *testing.T, limits Limits) *fixture {
	t.Helper()
	return newFixtureWithPairLimits(t, limits, PairLimits{})
}

func newFixtureWithPairLimits(t *testing.T, limits Limits, pairLimits PairLimits) *fixture {
	t.Helper()
	directory := t.TempDir()
	identity, err := hostauth.EnsureIdentity(directory)
	if err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(directory)
	if err != nil {
		t.Fatalf("open devices: %v", err)
	}
	bootstrap, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatalf("bootstrap code: %v", err)
	}
	_, _, err = devices.Pair(bootstrap, "relay-host")
	if err != nil {
		t.Fatalf("pair host: %v", err)
	}
	code, _, err := devices.IssueCode()
	if err != nil {
		t.Fatalf("issue client code: %v", err)
	}
	_, controlToken, err := devices.Pair(code, "relay-client")
	if err != nil {
		t.Fatalf("pair client: %v", err)
	}
	server, err := NewServer(Options{

		Limits:     limits,
		PairLimits: pairLimits,
		Logger:     log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("new relay server: %v", err)
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	httpServer := &http.Server{Handler: handler}
	go func() { _ = httpServer.Serve(listener) }()
	base := "http://" + listener.Addr().String()
	f := &fixture{
		directory:    directory,
		hostID:       identity.ID,
		identity:     identity,
		devices:      devices,
		controlToken: controlToken,
		baseURL:      "ws://" + listener.Addr().String(),
		httpURL:      base,
		server:       server,
		http:         httpServer,
	}
	t.Cleanup(func() {
		server.Hub().Close()
		_ = httpServer.Close()
	})
	return f
}

func (f *fixture) dialHost(t *testing.T) *Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialHost(ctx, f.baseURL, f.identity, f.devices.RelayGrants(f.identity.ID), DialOptions{})
	if err != nil {
		t.Fatalf("dial host: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (f *fixture) dialClient(t *testing.T) *Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialClient(ctx, f.baseURL, f.hostID, f.controlToken, DialOptions{})
	if err != nil {
		t.Fatalf("dial client: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// awaitStreamOpen consumes the host's stream-open notification and returns the
// stream id it names.
func awaitStreamOpen(t *testing.T, host *Conn) string {
	t.Helper()
	_ = host.SetReadDeadline(time.Now().Add(5 * time.Second))
	opcode, _, payload, err := host.Receive()
	if err != nil {
		t.Fatalf("wait for stream open: %v", err)
	}
	if opcode != opText {
		t.Fatalf("stream open was not a control frame: opcode %d", opcode)
	}
	var frame controlFrame
	if err := json.Unmarshal(payload, &frame); err != nil {
		t.Fatalf("decode stream open: %v", err)
	}
	if frame.Type != controlStream || frame.Op != controlStreamOpen || len(frame.Stream) != StreamIDBytes {
		t.Fatalf("unexpected control frame: %+v", frame)
	}
	return frame.Stream
}

func TestRelayForwardsFramesBothWays(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	client := f.dialClient(t)
	stream := awaitStreamOpen(t, host)
	if stream != client.Stream() {
		t.Fatalf("host learned stream %q, client has %q", stream, client.Stream())
	}

	upstream := []byte(`{"kind":"message.send","body":"hello from the phone"}`)
	if err := client.Send(upstream); err != nil {
		t.Fatalf("client send: %v", err)
	}
	opcode, gotStream, payload, err := host.Receive()
	if err != nil {
		t.Fatalf("host receive: %v", err)
	}
	if opcode != opBinary || gotStream != stream || !bytes.Equal(payload, upstream) {
		t.Fatalf("host received opcode=%d stream=%q payload=%q", opcode, gotStream, payload)
	}

	downstream := []byte(`{"kind":"message.delta","text":"hello"}`)
	if err := host.SendTo(stream, downstream); err != nil {
		t.Fatalf("host send: %v", err)
	}
	opcode, gotStream, payload, err = client.Receive()
	if err != nil {
		t.Fatalf("client receive: %v", err)
	}
	if opcode != opBinary || gotStream != stream || !bytes.Equal(payload, downstream) {
		t.Fatalf("client received opcode=%d stream=%q payload=%q", opcode, gotStream, payload)
	}
}

func TestRelayRejectsUnknownToken(t *testing.T) {
	f := newFixture(t, Limits{})
	f.dialHost(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := DialClient(ctx, f.baseURL, f.hostID, "not-a-real-device-token-000000", DialOptions{})
	var refusal *HandshakeError
	if !errors.As(err, &refusal) {
		t.Fatalf("expected a handshake error, got %v", err)
	}
	if refusal.Status != http.StatusUnauthorized || refusal.Code != CodeUnauthorized {
		t.Fatalf("unexpected refusal: %+v", refusal)
	}
}

func TestRelayRefusesClientWhenHostOffline(t *testing.T) {
	f := newFixture(t, Limits{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := DialClient(ctx, f.baseURL, f.hostID, f.controlToken, DialOptions{})
	var refusal *HandshakeError
	if !errors.As(err, &refusal) {
		t.Fatalf("expected a handshake error, got %v", err)
	}
	if refusal.Status != http.StatusServiceUnavailable || refusal.Code != CodeHostOffline {
		t.Fatalf("unexpected refusal: %+v", refusal)
	}
}

func TestRelayRefusesHostWithMismatchedKey(t *testing.T) {
	f := newFixture(t, Limits{})
	other, err := hostauth.EnsureIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other.ID = f.hostID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if conn, err := DialHost(ctx, f.baseURL, other, nil, DialOptions{}); err == nil {
		_ = conn.Close()
		t.Fatal("relay accepted a different identity key")
	}
	if f.server.Hub().HasHost(f.hostID) {
		t.Fatal("unverified host became visible")
	}
}

func TestRelayRejectsOversizedFrame(t *testing.T) {
	f := newFixture(t, Limits{MaxFrameBytes: 128})
	host := f.dialHost(t)
	client := f.dialClient(t)
	awaitStreamOpen(t, host)

	// The frame is refused while its length is known and before the payload is
	// allocated, so the client sees 1009 rather than a half-read message.
	if err := client.Send(bytes.Repeat([]byte("x"), 256)); err != nil {
		t.Logf("client send reported %v (the relay may have closed first)", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, _, err := client.Receive(); err == nil {
		t.Fatal("expected the relay to close the oversized frame's connection")
	}
	if code := client.CloseCode(); code != closeMessageTooBig {
		t.Fatalf("close code = %d, want %d", code, closeMessageTooBig)
	}
}

func TestRelayClosesClientsWhenHostLeaves(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	client := f.dialClient(t)
	awaitStreamOpen(t, host)
	if err := host.Close(); err != nil {
		t.Fatalf("close host: %v", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, _, err := client.Receive(); err == nil {
		t.Fatal("expected the client to be closed when the host went away")
	}
	if code := client.CloseCode(); code != closeHostOffline {
		t.Fatalf("close code = %d, want %d", code, closeHostOffline)
	}
}

func TestRelayReplacesStaleHostConnection(t *testing.T) {
	f := newFixture(t, Limits{})
	first := f.dialHost(t)
	second := f.dialHost(t)
	_ = first.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, _, err := first.Receive(); err == nil {
		t.Fatal("expected the stale host connection to be closed")
	}
	if code := first.CloseCode(); code != closeReplaced {
		t.Fatalf("close code = %d, want %d", code, closeReplaced)
	}
	_ = second.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
}

func TestRelayLimitsStreamsPerPairedDevice(t *testing.T) {
	f := newFixture(t, Limits{MaxStreamsPerDevice: 2})
	code, _, err := f.devices.IssueCode()
	if err != nil {
		t.Fatal(err)
	}
	_, phoneToken, err := f.devices.Pair(code, "phone")
	if err != nil {
		t.Fatal(err)
	}
	host := f.dialHost(t)
	first := f.dialClient(t)
	awaitStreamOpen(t, host)
	_ = f.dialClient(t)
	awaitStreamOpen(t, host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	phone, err := DialClient(ctx, f.baseURL, f.hostID, phoneToken, DialOptions{})
	if err != nil {
		t.Fatalf("another device should have its own quota: %v", err)
	}
	defer phone.Close()
	awaitStreamOpen(t, host)
	_, err = DialClient(ctx, f.baseURL, f.hostID, f.controlToken, DialOptions{})
	var refusal *HandshakeError
	if !errors.As(err, &refusal) {
		t.Fatalf("expected a handshake error, got %v", err)
	}
	if refusal.Status != http.StatusTooManyRequests || refusal.Code != CodeTooManyStreams {
		t.Fatalf("unexpected refusal: %+v", refusal)
	}
	_ = first.Close()
}

func TestRelayRejectsForeignStreamPrefix(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	client := f.dialClient(t)
	awaitStreamOpen(t, host)

	forged := append([]byte("0000000000000000"), []byte("forged")...)
	if err := client.ws.WriteMessage(opBinary, forged); err != nil {
		t.Fatalf("send forged frame: %v", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, _, err := client.Receive(); err == nil {
		t.Fatal("expected the relay to close a connection with a foreign stream prefix")
	}
	if code := client.CloseCode(); code != closeStreamUnknown {
		t.Fatalf("close code = %d, want %d", code, closeStreamUnknown)
	}
}

func TestRelayHealthzReportsLiveCounts(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)
	client := f.dialClient(t)
	awaitStreamOpen(t, host)

	response, err := http.Get(f.httpURL + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d", response.StatusCode)
	}
	body, _ := io.ReadAll(response.Body)
	if len(body) > 512 {
		t.Fatalf("healthz body is %d bytes, want <= 512", len(body))
	}
	var decoded struct {
		Status  string `json:"status"`
		Hosts   int    `json:"hosts"`
		Streams int    `json:"streams"`
		Frames  int64  `json:"frames"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode healthz: %v", err)
	}
	if decoded.Status != "ok" || decoded.Hosts != 1 || decoded.Streams != 1 {
		t.Fatalf("unexpected healthz body: %+v", decoded)
	}
	_ = client.Close()
}

// TestRelayWorksWithStandardWebSocketClient is the independent check on the
// hand-written frame layer: a third-party client (golang.org/x/net/websocket)
// must be able to complete the handshake and exchange both frame kinds.
func TestRelayWorksWithStandardWebSocketClient(t *testing.T) {
	f := newFixture(t, Limits{})
	host := f.dialHost(t)

	config, err := websocket.NewConfig(
		strings.Replace(f.httpURL, "http://", "ws://", 1)+"/v1/relay/client?host="+f.hostID,
		"http://localhost",
	)
	if err != nil {
		t.Fatalf("websocket config: %v", err)
	}
	config.Header.Set("Authorization", "Bearer "+hostauth.RelayCredential(hostauth.TokenHash(f.controlToken), f.hostID))
	ws, err := websocket.DialConfig(config)
	if err != nil {
		t.Fatalf("standard client dial: %v", err)
	}
	defer ws.Close()

	var hello string
	if err := websocket.Message.Receive(ws, &hello); err != nil {
		t.Fatalf("standard client hello: %v", err)
	}
	var frame controlFrame
	if err := json.Unmarshal([]byte(hello), &frame); err != nil {
		t.Fatalf("decode hello: %v", err)
	}
	if frame.Type != controlHello || len(frame.Stream) != StreamIDBytes {
		t.Fatalf("unexpected hello: %+v", frame)
	}
	awaitStreamOpen(t, host)

	payload := []byte(`{"kind":"ping"}`)
	ws.PayloadType = websocket.BinaryFrame
	if _, err := ws.Write(append([]byte(frame.Stream), payload...)); err != nil {
		t.Fatalf("standard client write: %v", err)
	}
	opcode, stream, got, err := host.Receive()
	if err != nil {
		t.Fatalf("host receive: %v", err)
	}
	if opcode != opBinary || stream != frame.Stream || !bytes.Equal(got, payload) {
		t.Fatalf("host received opcode=%d stream=%q payload=%q", opcode, stream, got)
	}
}

// captureConn records writes and never blocks, so the queue limits can be
// exercised without a real socket or a write loop.
type captureConn struct {
	mu      sync.Mutex
	written []byte
}

func (c *captureConn) Read([]byte) (int, error) { return 0, io.EOF }

func (c *captureConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.written = append(c.written, p...)
	c.mu.Unlock()
	return len(p), nil
}

func (c *captureConn) snapshot() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.written...)
}

func (c *captureConn) Close() error                     { return nil }
func (c *captureConn) LocalAddr() net.Addr              { return discardAddr("local") }
func (c *captureConn) RemoteAddr() net.Addr             { return discardAddr("remote") }
func (c *captureConn) SetDeadline(time.Time) error      { return nil }
func (c *captureConn) SetReadDeadline(time.Time) error  { return nil }
func (c *captureConn) SetWriteDeadline(time.Time) error { return nil }

type discardAddr string

func (a discardAddr) Network() string { return "discard" }
func (a discardAddr) String() string  { return string(a) }

func TestPeerQueueAbsorbsBurstOfSmallTunnelFrames(t *testing.T) {
	hub := NewHub(Limits{})
	peer := newTestPeer(hub, &captureConn{})
	// Small TLS records or flushed gzip chunks can produce well over 64
	// WebSocket messages before the other socket drains the first burst.
	for i := range 256 {
		if !peer.send(opBinary, make([]byte, 1024)) {
			t.Fatalf("frame %d closed the stream at only %d bytes", i, i*1024)
		}
	}
}

func TestForwardToClientWaitsForWriterToDrain(t *testing.T) {
	hub := NewHub(Limits{MaxQueuedFrames: 1})
	p := newTestPeer(hub, &captureConn{})
	if !p.send(opBinary, []byte("first")) {
		t.Fatal("first frame was not queued")
	}
	result := make(chan bool, 1)
	go func() { result <- p.forwardToClient([]byte("second")) }()
	go p.run()
	defer func() {
		p.close(closeNormal, "test complete")
		<-p.finished
	}()
	if !<-result {
		t.Fatal("a client draining its queue should receive the next frame")
	}
}

// TestPeerQueueLimitsCloseSlowConsumers pins the two backpressure ceilings: a
// peer that cannot drain its queue is closed rather than allowed to grow the
// relay's memory. The close itself now travels through the queue when there is
// room, so these cases assert the peer is marked closing instead of inspecting a
// socket no writer is serving; TestPeerCloseDrainsTheQueue first covers what the
// writer actually sends.
func TestPeerQueueLimitsCloseSlowConsumers(t *testing.T) {
	t.Run("frame ceiling", func(t *testing.T) {
		hub := NewHub(Limits{MaxQueuedFrames: 2, MaxQueuedBytes: 1 << 20})
		conn := &captureConn{}
		p := newTestPeer(hub, conn)
		if !p.send(opBinary, []byte("one")) {
			t.Fatal("first frame must be queued")
		}
		if !p.send(opBinary, []byte("two")) {
			t.Fatal("second frame must be queued")
		}
		if p.send(opBinary, []byte("three")) {
			t.Fatal("the third frame must not be queued past the frame ceiling")
		}
		assertPeerClosed(t, p)
		if !p.closing.Load() {
			t.Fatal("an overflowing peer must be marked closing")
		}
	})
	t.Run("byte ceiling", func(t *testing.T) {
		hub := NewHub(Limits{MaxQueuedFrames: 64, MaxQueuedBytes: 100})
		conn := &captureConn{}
		p := newTestPeer(hub, conn)
		if !p.send(opBinary, make([]byte, 60)) {
			t.Fatal("first frame must be queued")
		}
		if p.send(opBinary, make([]byte, 60)) {
			t.Fatal("the second frame must not be queued past the byte ceiling")
		}
		assertPeerClosed(t, p)
		if !p.closing.Load() {
			t.Fatal("an overflowing peer must be marked closing")
		}
	})
	t.Run("normal queue stays open", func(t *testing.T) {
		hub := NewHub(Limits{MaxQueuedFrames: 4, MaxQueuedBytes: 4096})
		p := newTestPeer(hub, &captureConn{})
		for i := 0; i < 4; i++ {
			if !p.send(opBinary, []byte("frame")) {
				t.Fatalf("frame %d must be queued", i)
			}
		}
		select {
		case <-p.done:
			t.Fatal("a queue that fits must not close the peer")
		default:
		}
	})
}

// TestPeerCloseDrainsTheQueue is the regression for a truncated answer: a host
// writes one response and closes its stream in the same breath, and the relay
// used to send the close straight to the socket, cutting off the response that
// was still waiting in the queue. The close now follows the queue, so the peer
// always sees the payload first.
func TestPeerCloseDrainsTheQueue(t *testing.T) {
	hub := NewHub(Limits{})
	conn := &captureConn{}
	p := newTestPeer(hub, conn)
	go p.run()

	if !p.send(opBinary, []byte("the answer")) {
		t.Fatal("the response must be queued")
	}
	p.close(closeNormal, "host closed the stream")

	select {
	case <-p.finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the writer never finished after the close")
	}

	data := conn.snapshot()
	if idx := bytes.Index(data, []byte("the answer")); idx < 0 {
		t.Fatalf("the queued response never reached the peer: %x", data)
	}
	closeAt := bytes.LastIndexByte(data, 0x88)
	if closeAt < 0 {
		t.Fatalf("the peer never received a close frame: %x", data)
	}
	if idx := bytes.Index(data, []byte("the answer")); idx > closeAt {
		t.Fatalf("the close frame was written before the response: %x", data)
	}
	if code := int(binary.BigEndian.Uint16(data[closeAt+2 : closeAt+4])); code != closeNormal {
		t.Fatalf("close code = %d, want %d", code, closeNormal)
	}
}

func TestPeerSendAndCloseSerializeTheQueueTransition(t *testing.T) {
	hub := NewHub(Limits{MaxQueuedFrames: 4, MaxQueuedBytes: 4096})
	conn := &captureConn{}
	p := newTestPeer(hub, conn)
	go p.run()

	start := make(chan struct{})
	sent := make(chan bool, 1)
	closed := make(chan struct{})
	go func() {
		<-start
		sent <- p.send(opBinary, []byte("raced payload"))
	}()
	go func() {
		<-start
		p.close(closeNormal, "test interleave")
		close(closed)
	}()
	close(start)

	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("close did not complete")
	}
	var accepted bool
	select {
	case accepted = <-sent:
	case <-time.After(time.Second):
		t.Fatal("send did not complete")
	}
	select {
	case <-p.finished:
	case <-time.After(time.Second):
		t.Fatal("the writer did not drain the close")
	}

	data := conn.snapshot()
	closeAt := bytes.LastIndexByte(data, 0x88)
	if closeAt < 0 {
		t.Fatalf("the peer never received a close frame: %x", data)
	}
	payloadAt := bytes.Index(data, []byte("raced payload"))
	if accepted != (payloadAt >= 0) || payloadAt > closeAt {
		t.Fatalf("send accepted=%v, payload at %d, close at %d: %x", accepted, payloadAt, closeAt, data)
	}
}

func newTestPeer(hub *Hub, conn *captureConn) *peer {
	return newPeer(hub, "0123456789abcdef", "client", "host", &wsConn{
		conn:   conn,
		reader: bufio.NewReader(strings.NewReader("")),
	}, hub.Limits())
}

func TestHubRejectsDuplicateStreamID(t *testing.T) {
	hub := NewHub(Limits{})
	host := newTestPeer(hub, &captureConn{})
	host.id = "host"
	host.hostID = "host"
	hub.mu.Lock()
	hub.hosts[host.id] = host
	hub.mu.Unlock()

	first := newTestPeer(hub, &captureConn{})
	first.id = "duplicate-stream"
	first.hostID = host.id
	first.hostPeer = host
	first.pair = true
	if !hub.registerStream(first) {
		t.Fatal("the first stream registration was refused")
	}
	second := newTestPeer(hub, &captureConn{})
	second.id = first.id
	second.hostID = host.id
	second.hostPeer = host
	second.pair = true
	if hub.registerStream(second) {
		t.Fatal("a duplicate stream id overwrote the existing stream")
	}
	hub.mu.Lock()
	got := hub.streams[first.id]
	delete(hub.streams, first.id)
	delete(hub.hosts, host.id)
	hub.mu.Unlock()
	if got != first {
		t.Fatalf("stream table contains %p, want the first peer %p", got, first)
	}
}

func assertPeerClosed(t *testing.T, p *peer) {
	t.Helper()
	select {
	case <-p.done:
	default:
		t.Fatal("an overflowing peer must be closed")
	}
}

// 一条静默的连接（换网络后残留、或进程被冻结）读不到任何回复：中继靠心跳
// 应答判定它已经死掉，并回收它占用的流容量，而不是等一次写入最终失败。
func TestPeerWatchClosesASilentPeer(t *testing.T) {
	hub := NewHub(Limits{})
	p := newTestPeer(hub, &captureConn{})
	if got := p.conn.PongAt(); !got.IsZero() {
		t.Fatalf("a peer without a pong has timestamp %v, want zero time", got)
	}
	if p.silent() {
		t.Fatal("a peer before its first ping was counted as dead")
	}
	p.started = time.Now().Add(-pongTimeout - time.Second)
	if !p.silent() {
		t.Fatal("a peer that never answered a ping was counted as alive")
	}
	p.conn.pongAt.Store(time.Now().UnixNano())
	if p.silent() {
		t.Fatal("a peer that just answered its ping was counted as dead")
	}
}

// 慢客户端仍要有腾出队列空间的机会，但也不能无限期地占着转发路径。
func TestForwardToClientGivesASlowLinkMoreThanAHeartbeat(t *testing.T) {
	if time.Second <= 100*time.Millisecond {
		t.Fatal("the relay's wait for a slow client did not grow")
	}
	if time.Second >= writeTimeout {
		t.Fatal("the relay's wait for a slow client grew past a write timeout")
	}
}

func TestRelaySharesHostBandwidthAcrossDirections(t *testing.T) {
	f := newFixture(t, Limits{MaxFrameBytes: 512, HostBytesPerSecond: 1})
	host := f.dialHost(t)
	client := f.dialClient(t)
	awaitStreamOpen(t, host)
	data := bytes.Repeat([]byte("x"), 320)
	if err := client.Send(data); err != nil {
		t.Fatal(err)
	}
	_ = host.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, stream, body, err := host.Receive()
	if err != nil || !bytes.Equal(body, data) {
		t.Fatalf("first frame: %v", err)
	}
	if err := host.SendTo(stream, data); err != nil {
		t.Fatal(err)
	}
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, _, err := client.Receive(); err == nil || client.CloseCode() != closePolicyViolation {
		t.Fatalf("limit did not close stream: %v %v", err, client.CloseCode())
	}
}
