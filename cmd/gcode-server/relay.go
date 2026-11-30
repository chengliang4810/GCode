package main

// 宿主的出站接入：宿主主动拨号到中继，把自己"挂"在中继上；外部客户端连中继，
// 中继把每条客户端连接变成宿主上的一条字节流。宿主在这条流里跑真正的 TLS
// 服务端，所以中继只转字节，看不到任何正文、凭据或会话内容。
//
//	client ──wss──▶ relay ──wss──▶ host
//	                                  └─ relayListener.Accept → tls.Server → http.Server
//
// 这条路径取代了"公网端口直接暴露"。宿主的本地监听退到回环，只留给本机运维
// 与调试；公网入口只有中继。

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gcode/internal/relay"
	"gcode/internal/remote"
)

const (
	// relayInitialBackoff / relayMaxBackoff 是断线重连的指数退避区间。
	// 上限 30 秒：中继重启通常在半分钟内恢复，再慢也不该让宿主每秒敲门。
	relayInitialBackoff = time.Second
	relayMaxBackoff     = 30 * time.Second
	// relayStreamHandshakeTimeout 是一条流内 TLS 握手的上限。握手迟迟不完成
	// 的流直接放弃，免得半个连接长期占用一条中继流。
	relayStreamHandshakeTimeout = 15 * time.Second
)

// readRelayToken 从文件读设备 token。它只能来自文件：命令行会留在进程列表、
// shell 历史和编排器日志里，那三处都不该出现凭据。
func readRelayToken(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("--relay needs --relay-token-file; the token is read from a file so it never reaches a command line or a log")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read relay token file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", errors.New("relay token file is empty")
	}
	return token, nil
}

// nextRelayBackoff doubles the wait up to the ceiling.
func nextRelayBackoff(current time.Duration) time.Duration {
	next := current * 2
	if next > relayMaxBackoff {
		return relayMaxBackoff
	}
	return next
}

// tunnelTLSConfig builds the certificate the host presents inside the tunnel.
// It is the same material the local listener uses, so a client sees one
// certificate whichever path it takes. A nil result means the operator
// configured no certificate at all: a plaintext local listener is still allowed
// on loopback, but a tunnel is then refused by the caller because the relay
// would otherwise carry cleartext credentials.
func tunnelTLSConfig(certificate, privateKey string, selfSigned bool, configDirectory string, address net.Addr) (*tls.Config, *remote.SelfSignedCertificate, error) {
	switch {
	case certificate != "":
		pair, err := tls.LoadX509KeyPair(certificate, privateKey)
		if err != nil {
			return nil, nil, err
		}
		return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}, nil, nil
	case selfSigned:
		material, err := remote.EnsureSelfSigned(filepath.Join(configDirectory, "tls"), remote.ListenerSelfSignedHosts(address))
		if err != nil {
			return nil, nil, err
		}
		pair, err := tls.LoadX509KeyPair(material.CertificatePath, material.PrivateKeyPath)
		if err != nil {
			return nil, nil, err
		}
		return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}, &material, nil
	default:
		return nil, nil, nil
	}
}

// loopbackListener reports whether a listener only accepts this machine's
// connections. It decides which startup sentence the operator sees, so it errs
// towards "not loopback" rather than claiming a private listener that is not.
func loopbackListener(address net.Addr) bool {
	tcp, ok := address.(*net.TCPAddr)
	return ok && tcp.IP.IsLoopback()
}

// sleepContext waits for d unless the process is shutting down first.
func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// relayBridge keeps one host connection to the relay alive and hands every
// accepted stream to the HTTP server as a TLS connection. A dropped relay
// connection never stops the host: sessions, tasks and storage live in memory
// and on disk, not in the tunnel.
type relayBridge struct {
	server    *http.Server
	tlsConfig *tls.Config
	logger    *log.Logger
	// pairHandler serves the unauthenticated pairing stream. It is the same
	// protocol handler wrapped in pairOnly, so the host's own pairing rules and
	// rate limits are the only authority even on that route.
	pairHandler http.Handler
	// dial is the registration step. It is a field so a test can drive the
	// bridge without a live relay.
	dial   func(context.Context) (*relay.Conn, error)
	hostID string
	// mu guards conn: announceDevice runs on the pairing request's goroutine,
	// while Run swaps the connection on every reconnect.
	mu   sync.Mutex
	conn *relay.Conn
}

// Run dials until ctx ends, serving inside the tunnel while it lasts. It only
// returns nil: a relay outage is retried, never fatal.
func (b *relayBridge) Run(ctx context.Context) error {
	backoff := relayInitialBackoff
	for {
		if ctx.Err() != nil {
			return nil
		}
		conn, err := b.dial(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			// 只记原因与退避，不记 token：拨号用的凭据在 DialHost 内部。
			b.logger.Printf("relay dial failed: %v; retrying in %s", err, backoff)
			if !sleepContext(ctx, backoff) {
				return nil
			}
			backoff = nextRelayBackoff(backoff)
			continue
		}
		backoff = relayInitialBackoff
		b.logger.Printf("relay connected: host=%s remote=%s", b.hostID, conn.RemoteAddr())
		b.setConn(conn)
		listener := newRelayListener(conn, b.hostID, b.tlsConfig, b.pairHandler, b.logger)
		served := make(chan struct{})
		go func() {
			_ = b.server.Serve(listener)
			close(served)
		}()
		select {
		case <-ctx.Done():
			_ = listener.Close()
			<-served
			b.setConn(nil)
			_ = conn.Close()
			return nil
		case <-listener.Done():
		}
		_ = listener.Close()
		<-served
		b.setConn(nil)
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil
		}
		b.logger.Printf("relay disconnected: host=%s cause=%v; retrying in %s", b.hostID, listener.Err(), backoff)
		if !sleepContext(ctx, backoff) {
			return nil
		}
		backoff = nextRelayBackoff(backoff)
	}
}

// setConn records the live relay connection for announcements. A nil value
// means the tunnel is down, so an announcement is dropped rather than queued:
// the copied device table and a later sync remain the durable path.
func (b *relayBridge) setConn(conn *relay.Conn) {
	b.mu.Lock()
	b.conn = conn
	b.mu.Unlock()
}

// announceDevice tells the relay about a device the pairing exchange just
// admitted. Only the token hash travels: the relay authenticates by comparing
// hashes, so it never needs the credential itself and cannot forge one.
//
// The announcement is best effort. A host that is not connected to a relay has
// nothing to announce to, and a frame that fails to write is not a pairing
// failure - the device holds a token the host already wrote to its own table.
func (b *relayBridge) announceDevice(device remote.Device, tokenHash string) {
	if tokenHash == "" {
		return
	}
	b.mu.Lock()
	conn := b.conn
	b.mu.Unlock()
	if conn == nil {
		return
	}
	if err := conn.AnnounceDevice(device.ID, string(device.Scope), tokenHash); err != nil {
		b.logger.Printf("relay device announcement failed: %v", err)
	}
}

// relayAddr names the tunnel listener in logs and error messages. It carries
// the host id, never the relay token.
type relayAddr struct{ hostID string }

func (a relayAddr) Network() string { return "relay" }
func (a relayAddr) String() string  { return "relay/" + a.hostID }

// relayListener adapts the relay's accepted byte streams to net.Listener, so the
// existing http.Server serves tunneled connections with no protocol change.
// Every stream is wrapped in tls.Server before it is handed over: TLS ends at
// the host, and the relay only forwards the ciphertext.
type relayListener struct {
	conn        *relay.Conn
	hostID      string
	tlsConfig   *tls.Config
	pairHandler http.Handler
	logger      *log.Logger
	accepted    chan net.Conn
	done        chan struct{}
	closeOnce   sync.Once
	mu          sync.Mutex
	err         error
}

func newRelayListener(conn *relay.Conn, hostID string, tlsConfig *tls.Config, pairHandler http.Handler, logger *log.Logger) *relayListener {
	l := &relayListener{
		conn:        conn,
		hostID:      hostID,
		tlsConfig:   tlsConfig,
		pairHandler: pairHandler,
		logger:      logger,
		accepted:    make(chan net.Conn),
		done:        make(chan struct{}),
	}
	go l.acceptStreams()
	return l
}

// acceptStreams is the only caller of AcceptStream: one accepted stream becomes
// one TLS server connection.
func (l *relayListener) acceptStreams() {
	for {
		stream, err := l.conn.AcceptStream()
		if err != nil {
			l.finish(err)
			return
		}
		go l.secure(stream)
	}
}

// secure completes the TLS handshake before the stream reaches http.Server, so
// a peer that never finishes a handshake cannot occupy a server goroutine.
//
// A pairing stream stops here instead: it never reaches the host's main server.
// It gets one request's worth of the same handler, restricted to POST /v1/pair,
// so the only thing an unpaired device can do through the relay is redeem a code
// the host issued.
func (l *relayListener) secure(stream relay.Stream) {
	secured := tls.Server(stream, l.tlsConfig)
	_ = secured.SetDeadline(time.Now().Add(relayStreamHandshakeTimeout))
	if err := secured.Handshake(); err != nil {
		// 只记原因：失败握手里可能带着客户端明文，绝不打印。
		l.logger.Printf("relay stream TLS handshake failed: %v", err)
		_ = stream.Close()
		return
	}
	_ = secured.SetDeadline(time.Time{})
	if stream.Pair() {
		l.servePair(secured, stream.Origin())
		return
	}
	select {
	case l.accepted <- secured:
	case <-l.done:
		_ = secured.Close()
	}
}

// servePair answers the pairing exchange and then ends the stream. The
// connection is presented to the handler with the client's own address, which
// the relay reported, so the host's per-origin pairing limits stay meaningful
// even though every tunnelled connection arrives from the relay itself.
func (l *relayListener) servePair(conn net.Conn, origin string) {
	handler := l.pairHandler
	if handler == nil {
		l.logger.Printf("relay pairing stream refused: this host has no pairing handler")
		_ = conn.Close()
		return
	}
	server := &http.Server{
		Handler:           pairOnly(handler, l.logger),
		ReadHeaderTimeout: relayStreamHandshakeTimeout,
		MaxHeaderBytes:    64 << 10,
	}
	server.SetKeepAlivesEnabled(false)
	listener := newSingleConnListener(withOrigin(conn, origin))
	// The server keeps waiting for a second connection after the first one is
	// served, so closing the listener is what ends this stream. ConnState says
	// when the one connection is done, and then Serve returns instead of sitting
	// on a placeholder stream for the life of the tunnel.
	server.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed || state == http.StateHijacked {
			_ = listener.Close()
		}
	}
	_ = server.Serve(listener)
	_ = listener.Close()
	_ = conn.Close()
}

// pairOnly is the entire policy for the unauthenticated stream: redeem a code,
// nothing else. Everything the host offers beyond that needs a device token,
// and a device that has one is not a pairing stream.
//
// A refusal is logged with the request line it saw. That is the only place an
// unpaired device's request shape is visible (the relay cannot read the tunnel),
// so a client that pairs correctly everywhere except through the relay can be
// diagnosed from the host's own log instead of guessing.
func pairOnly(next http.Handler, logger *log.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || strings.TrimSuffix(r.URL.Path, "/") != "/v1/pair" {
			if logger != nil {
				logger.Printf("pairing stream refused %s %q from %s", r.Method, r.URL.Path, r.RemoteAddr)
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{
				"code":    "pairing-only",
				"message": "this stream carries the pairing exchange and nothing else",
			}})
			return
		}
		if logger != nil {
			logger.Printf("pairing stream served %s %q from %s", r.Method, r.URL.Path, r.RemoteAddr)
		}
		next.ServeHTTP(w, r)
	})
}

// singleConnListener hands http.Server exactly one connection. Serve returns
// once that connection is done, which is how one relay stream becomes one
// pairing exchange rather than a listening socket.
type singleConnListener struct {
	conn net.Conn
	done chan struct{}
	once sync.Once
}

func newSingleConnListener(conn net.Conn) *singleConnListener {
	return &singleConnListener{conn: conn, done: make(chan struct{})}
}

func (l *singleConnListener) Accept() (net.Conn, error) {
	if l.conn != nil {
		conn := l.conn
		l.conn = nil
		return conn, nil
	}
	<-l.done
	return nil, net.ErrClosed
}

func (l *singleConnListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *singleConnListener) Addr() net.Addr { return relayAddr{hostID: "pair"} }

// originConn rewrites RemoteAddr to the address the relay reported. The host's
// pairing limits are keyed by origin, and behind a relay the socket's peer is
// always the relay; without this every phone would share one window.
type originConn struct {
	net.Conn
	origin net.Addr
}

func (c originConn) RemoteAddr() net.Addr {
	if c.origin == nil {
		return c.Conn.RemoteAddr()
	}
	return c.origin
}

// withOrigin wraps conn so the handler reads the client's address instead of the
// relay's. An unparsable origin falls back to the socket's own peer.
func withOrigin(conn net.Conn, origin string) net.Conn {
	ip := net.ParseIP(origin)
	if ip == nil {
		return conn
	}
	return originConn{Conn: conn, origin: &net.TCPAddr{IP: ip}}
}

// Accept implements net.Listener.
func (l *relayListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.accepted:
		return conn, nil
	case <-l.done:
		return nil, l.reason()
	}
}

// Close releases the tunnel listener. The relay connection itself is closed by
// the bridge, which owns its lifetime across reconnects.
func (l *relayListener) Close() error {
	l.finish(net.ErrClosed)
	return nil
}

// Addr implements net.Listener.
func (l *relayListener) Addr() net.Addr { return relayAddr{hostID: l.hostID} }

// Done is closed once the relay connection can no longer accept streams.
func (l *relayListener) Done() <-chan struct{} { return l.done }

// Err reports why the tunnel stopped accepting.
func (l *relayListener) Err() error { return l.reason() }

func (l *relayListener) reason() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err == nil {
		return net.ErrClosed
	}
	return l.err
}

func (l *relayListener) finish(err error) {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		l.err = err
		l.mu.Unlock()
		close(l.done)
	})
}
