package relay

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"gcode/internal/hostauth"
)

// handshakeBodyLimit bounds how much of a refused handshake's body the client
// reads while looking for a typed error code.
const handshakeBodyLimit = 4 << 10

const passwordHeader = "GCode-Relay-Password"

// CodeRelayPassword indicates that the relay password was missing or incorrect.
const CodeRelayPassword = "relay-password-required"

// HandshakeError is a refused upgrade. Status is the HTTP status and Code is the
// relay's stable identifier (see protocol.go), so a host or client can tell
// "host offline" from "bad token" without parsing prose.
type HandshakeError struct {
	Status  int
	Code    string
	Message string
}

func (e *HandshakeError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("relay refused the connection with status %d", e.Status)
	}
	return fmt.Sprintf("relay refused the connection with %d %s: %s", e.Status, e.Code, e.Message)
}

// DialOptions configures one relay connection.
type DialOptions struct {
	// Password is sent to the relay over WSS, independently of the device token.
	Password string
	// Token is the paired device token. It travels in the Authorization header,
	// never in the query string, so it cannot land in an access log.
	Token string
	// HostID defaults to the host id taken from the URL.
	HostID string
	// TLSConfig overrides the default verification. A self-signed relay needs
	// pinning here; the relay never disables verification itself.
	TLSConfig *tls.Config
	// Timeout bounds the TCP connect and the upgrade, including the initial hello.
	// Zero means 15 seconds.
	Timeout time.Duration
}

// Conn is one client-side relay connection, used both by a host and by a mobile
// client.
type Conn struct {
	ws     *wsConn
	stream string

	// 字节流视图（见 host_stream.go）。读循环惰性启动：只有第一次
	// OpenStream/AcceptStream 才会接管这个 socket 的读侧，此前
	// Send/Receive 的消息帧 API 照旧可用。
	streamOnce sync.Once
	streamMu   sync.Mutex
	streams    map[string]*acceptedStream
	accepts    chan *acceptedStream
	loopDone   chan struct{}
	loopErr    error
}

// DialHost connects to the relay as the host. The URL is the relay's base
// address, for example wss://relay.example:27656; the route and query are added
// here so both roles share one URL convention.
func DialHost(ctx context.Context, baseURL string, identity hostauth.Identity, grants []hostauth.RelayGrant, options DialOptions) (*Conn, error) {
	options.HostID = identity.ID
	conn, err := dial(ctx, baseURL, "host", "", options)
	if err != nil {
		return nil, err
	}
	if err := conn.proveHost(ctx, identity, grants); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func (c *Conn) proveHost(ctx context.Context, identity hostauth.Identity, grants []hostauth.RelayGrant) error {
	// Registration reads a challenge and a ready frame from the relay. The
	// socket deadline bounds a stuck relay, while this hook makes caller
	// cancellation immediate instead of waiting for the five-second deadline.
	stop := context.AfterFunc(ctx, func() { _ = c.ws.Close() })
	defer stop()
	deadline := time.Now().Add(registrationTimeout)
	if earlier, ok := ctx.Deadline(); ok && earlier.Before(deadline) {
		deadline = earlier
	}
	_ = c.SetReadDeadline(deadline)
	defer c.SetReadDeadline(time.Time{})
	var challenge []byte
	if err := readRegistration(c.ws, &challenge); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("read relay challenge: %w", err)
	}
	if len(challenge) != 32 {
		return errors.New("invalid relay challenge")
	}
	signature, err := identity.SignRegistration(registrationMessage(challenge))
	if err != nil {
		return err
	}
	if err := writeRegistration(c.ws, hostProof{PublicKey: identity.PublicKey(), Signature: signature, Grants: grants}); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return err
	}
	var result controlFrame
	if err := readRegistration(c.ws, &result); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("relay registration failed: %w", err)
	}
	if result.Type != controlReady {
		return errors.New("relay did not confirm registration")
	}
	if !stop() {
		return ctx.Err()
	}
	return nil
}

// DialClient connects to the relay as a client and completes the hello
// exchange, so a returned Conn always knows its stream id.
func DialClient(ctx context.Context, baseURL, hostID, token string, options DialOptions) (*Conn, error) {
	options.HostID = hostID
	if token == "" {
		return nil, errors.New("missing paired device token")
	}
	return dial(ctx, baseURL, "client", hostauth.RelayCredential(hostauth.TokenHash(token), hostID), options)
}

// DialPair connects to the relay as a device that has no token yet. It is the
// only connection the relay accepts without a credential, and it exists for one
// exchange: the host's pairing code turns this device into a real one, and every
// later connection presents the token that exchange returned.
//
// The returned Conn is already switched to the pairing stream: the host serves
// POST /v1/pair there and nothing else, so run the host's TLS inside it and
// speak the pairing request, exactly like a direct pairing connection.
func DialPair(ctx context.Context, baseURL, hostID string, options DialOptions) (*Conn, error) {
	options.HostID = hostID
	return dial(ctx, baseURL, "pair", "", options)
}

func dial(ctx context.Context, baseURL, role, token string, options DialOptions) (*Conn, error) {
	target, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return nil, err
	}
	if target.Scheme != "ws" && target.Scheme != "wss" {
		return nil, fmt.Errorf("relay URL must use ws or wss, got %q", target.Scheme)
	}
	if options.Password != "" && target.Scheme != "wss" {
		return nil, errors.New("a relay password requires wss")
	}
	if token != "" && target.Scheme == "ws" && !net.ParseIP(target.Hostname()).IsLoopback() {
		return nil, errors.New("a relay device token requires wss outside loopback")
	}
	hostID := options.HostID
	if hostID == "" {
		hostID = target.Query().Get("host")
	}
	if hostID == "" {
		return nil, errors.New("relay URL needs a host id")
	}
	route := "/v1/relay/" + role
	query := url.Values{"host": []string{hostID}}
	target.Path = strings.TrimSuffix(target.Path, "/") + route
	target.RawQuery = query.Encode()

	timeout := options.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var dialer net.Dialer
	port := target.Port()
	if port == "" {
		if target.Scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	socket, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(target.Hostname(), port))
	if err != nil {
		return nil, err
	}
	// A canceled dial must unblock every handshake read, including the HTTP
	// upgrade. Stop watching before handing a live socket to the caller.
	stop := context.AfterFunc(ctx, func() { _ = socket.Close() })
	conn, err := upgradeClient(ctx, socket, target, role, token, options)
	stop()
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = ctxErr
	}
	if err != nil {
		_ = socket.Close()
		return nil, err
	}
	return conn, nil
}

func upgradeClient(ctx context.Context, socket net.Conn, target *url.URL, role, token string, options DialOptions) (*Conn, error) {
	raw := socket
	if target.Scheme == "wss" {
		tlsConfig := options.TLSConfig
		if tlsConfig == nil {
			tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		config := tlsConfig.Clone()
		if config.ServerName == "" {
			config.ServerName = target.Hostname()
		}
		secure := tls.Client(raw, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		raw = secure
	}
	key, err := newHandshakeKey()
	if err != nil {
		return nil, err
	}
	request := "GET " + target.RequestURI() + " HTTP/1.1\r\n" +
		"Host: " + target.Host + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n"
	// A pairing connection has no token to state: the route it rides is the one
	// unauthenticated entry, and sending an empty bearer would only invite a
	// reader to think a credential had been checked.
	if token != "" {
		request += "Authorization: Bearer " + token + "\r\n"
	}
	if options.Password != "" {
		request += passwordHeader + ": " + base64.RawStdEncoding.EncodeToString([]byte(options.Password)) + "\r\n"
	}
	request += "\r\n"
	if _, err := io.WriteString(raw, request); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(raw)
	response, err := http.ReadResponse(reader, nil)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		defer response.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(response.Body, handshakeBodyLimit))
		_ = raw.Close()
		refusal := &HandshakeError{Status: response.StatusCode}
		var decoded apiError
		if json.Unmarshal(body, &decoded) == nil {
			refusal.Code = decoded.Error.Code
			refusal.Message = decoded.Error.Message
		}
		return nil, refusal
	}
	if !strings.EqualFold(response.Header.Get("Upgrade"), "websocket") {
		return nil, errors.New("relay did not switch protocols")
	}
	if accept := acceptKey(key); !strings.EqualFold(response.Header.Get("Sec-WebSocket-Accept"), accept) {
		return nil, errors.New("relay returned a wrong websocket accept key")
	}
	conn := &Conn{ws: &wsConn{conn: raw, reader: reader, maskWrites: true}}
	if role == "client" || role == "pair" {
		if err := conn.readHello(); err != nil {
			return nil, err
		}
	}
	return conn, nil
}

// readHello consumes the relay's first message and records the stream id.
func (c *Conn) readHello() error {
	opcode, payload, err := c.ws.ReadMessage(MaxFrameBytes)
	if err != nil {
		return err
	}
	if opcode != opText {
		return errors.New("relay hello was not a text frame")
	}
	var frame controlFrame
	if err := json.Unmarshal(payload, &frame); err != nil {
		return err
	}
	if frame.Type != controlHello || len(frame.Stream) != StreamIDBytes {
		return errors.New("relay hello did not carry a stream id")
	}
	c.stream = frame.Stream
	return nil
}

// Stream is the stream id the relay assigned; it is empty for a host connection.
func (c *Conn) Stream() string { return c.stream }

// Send forwards one opaque payload on this connection's own stream. A host
// connection has no single stream and must use SendTo.
func (c *Conn) Send(payload []byte) error {
	if c.stream == "" {
		return errors.New("this connection has no stream id; use SendTo")
	}
	if len(payload)+StreamIDBytes > MaxFrameBytes {
		return errTooLarge
	}
	frame := make([]byte, StreamIDBytes+len(payload))
	copy(frame, c.stream)
	copy(frame[StreamIDBytes:], payload)
	return c.ws.WriteMessage(opBinary, frame)
}

// SendTo forwards one payload on an explicit stream; hosts use it because a
// single host connection carries every client stream.
func (c *Conn) SendTo(stream string, payload []byte) error {
	if len(stream) != StreamIDBytes {
		return fmt.Errorf("stream id must be %d bytes", StreamIDBytes)
	}
	if len(payload)+StreamIDBytes > MaxFrameBytes {
		return errTooLarge
	}
	frame := make([]byte, StreamIDBytes+len(payload))
	copy(frame, stream)
	copy(frame[StreamIDBytes:], payload)
	return c.ws.WriteMessage(opBinary, frame)
}

// SendControl sends one relay control frame. Hosts use it in tests and in
// diagnostics; normal traffic does not need it.
func (c *Conn) SendControl(frame controlFrame) error {
	payload, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	return c.ws.WriteMessage(opText, payload)
}

// SyncGrants sends the current device authorization snapshot.
func (c *Conn) SyncGrants(grants []hostauth.RelayGrant) error {
	return c.SendControl(controlFrame{Type: controlGrants, Grants: grants})
}

// Receive returns the next frame. A forwarded payload is returned as a binary
// message with its stream prefix split off; a control frame is returned as text
// with the payload unchanged, so the caller can decode controlFrame itself.
//
// 一旦这条连接切到字节流模式（OpenStream/AcceptStream 之后），读侧归
// host_stream.go 的读循环所有，这里返回 ErrMessageMode 而不是抢字节。
func (c *Conn) Receive() (opcode byte, stream string, payload []byte, err error) {
	if c.streamOnceStarted() {
		return 0, "", nil, ErrMessageMode
	}
	opcode, data, err := c.ws.ReadMessage(MaxFrameBytes)
	if err != nil {
		return 0, "", nil, err
	}
	if opcode != opBinary {
		return opcode, "", data, nil
	}
	if len(data) < StreamIDBytes {
		return 0, "", nil, errors.New("forwarded frame has no stream prefix")
	}
	return opcode, string(data[:StreamIDBytes]), data[StreamIDBytes:], nil
}

// ReceiveControl decodes one control frame, ignoring forwarded payloads.
func (c *Conn) ReceiveControl() (controlFrame, error) {
	var frame controlFrame
	if c.streamOnceStarted() {
		return frame, ErrMessageMode
	}
	opcode, payload, err := c.ws.ReadMessage(ControlFrameBytes)
	if err != nil {
		return frame, err
	}
	if opcode != opText {
		return frame, errors.New("not a control frame")
	}
	err = json.Unmarshal(payload, &frame)
	return frame, err
}

// RemoteAddr names the relay socket this connection rides on. It is diagnostic
// only and never carries a credential.
func (c *Conn) RemoteAddr() net.Addr {
	if c.ws == nil || c.ws.conn == nil {
		return nil
	}
	return c.ws.conn.RemoteAddr()
}

// Close sends a normal close frame and drops the socket.
func (c *Conn) Close() error {
	return c.ws.WriteClose(closeNormal, "client closed")
}

// CloseCode is the last close code the peer sent, or zero. 4503 means the host
// went offline; 4409 means a newer host connection took over.
func (c *Conn) CloseCode() int {
	return int(c.ws.closeCode.Load())
}

// SetReadDeadline bounds the next read; tests and idle hosts use it.
func (c *Conn) SetReadDeadline(deadline time.Time) error {
	return c.ws.conn.SetReadDeadline(deadline)
}

// newHandshakeKey returns the 16 random bytes RFC 6455 requires, base64 encoded.
func newHandshakeKey() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(raw[:]), nil
}
