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
	// dial is the registration step. It is a field so a test can drive the
	// bridge without a live relay.
	dial   func(context.Context) (*relay.Conn, error)
	hostID string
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
		listener := newRelayListener(conn, b.hostID, b.tlsConfig, b.logger)
		served := make(chan struct{})
		go func() {
			_ = b.server.Serve(listener)
			close(served)
		}()
		select {
		case <-ctx.Done():
			_ = listener.Close()
			<-served
			_ = conn.Close()
			return nil
		case <-listener.Done():
		}
		_ = listener.Close()
		<-served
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
	conn      *relay.Conn
	hostID    string
	tlsConfig *tls.Config
	logger    *log.Logger
	accepted  chan net.Conn
	done      chan struct{}
	closeOnce sync.Once
	mu        sync.Mutex
	err       error
}

func newRelayListener(conn *relay.Conn, hostID string, tlsConfig *tls.Config, logger *log.Logger) *relayListener {
	l := &relayListener{
		conn:      conn,
		hostID:    hostID,
		tlsConfig: tlsConfig,
		logger:    logger,
		accepted:  make(chan net.Conn),
		done:      make(chan struct{}),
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
func (l *relayListener) secure(stream net.Conn) {
	secured := tls.Server(stream, l.tlsConfig)
	_ = secured.SetDeadline(time.Now().Add(relayStreamHandshakeTimeout))
	if err := secured.Handshake(); err != nil {
		// 只记原因：失败握手里可能带着客户端明文，绝不打印。
		l.logger.Printf("relay stream TLS handshake failed: %v", err)
		_ = stream.Close()
		return
	}
	_ = secured.SetDeadline(time.Time{})
	select {
	case l.accepted <- secured:
	case <-l.done:
		_ = secured.Close()
	}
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
