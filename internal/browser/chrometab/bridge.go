// Package chrometab controls a single tab explicitly shared by the Chrome extension.
package chrometab

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gcode/internal/browser"

	"golang.org/x/net/netutil"
	"golang.org/x/net/websocket"
)

const (
	inviteLifetime = 120 * time.Second
	helloTimeout   = 5 * time.Second
)

var extensionIDPattern = regexp.MustCompile(`^[a-p]{32}$`)

// Bridge owns the pending invitations and active grants for this desktop.
type Bridge struct {
	mu        sync.Mutex
	extension string
	nextGrant uint64
	sessions  map[string]*binding
}

// Each invitation owns its listener and socket. The bridge lock protects
// registration, handshake and the pending reply, never frame reads or writes.
type binding struct {
	bridge    *Bridge
	sessionID string
	listener  net.Listener
	expires   time.Time
	timer     *time.Timer
	token     string
	socket    net.Conn
	done      chan struct{}

	ws      *websocket.Conn
	origin  string
	grant   uint64
	nextID  uint64
	pending *request
	writeMu sync.Mutex
}

func New(extensionID string) *Bridge {
	b := &Bridge{sessions: make(map[string]*binding)}
	if extensionIDPattern.MatchString(extensionID) {
		b.extension = "chrome-extension://" + extensionID
	}
	return b
}

func (b *Bridge) Invite(sessionID string) (string, error) {
	if b.extension == "" || strings.TrimSpace(sessionID) == "" {
		return "", browser.ErrChromeAuthorization
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", browser.ErrUnavailable
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return "", browser.ErrUnavailable
	}
	s := &binding{
		bridge: b, sessionID: sessionID, listener: netutil.LimitListener(listener, 1),
		token: token, done: make(chan struct{}),
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sessions == nil {
		listener.Close()
		return "", browser.ErrUnavailable
	}
	if old := b.sessions[sessionID]; old != nil {
		old.closeLocked()
	}
	b.sessions[sessionID] = s
	s.expires = time.Now().Add(inviteLifetime)
	s.timer = time.AfterFunc(inviteLifetime, s.expire)
	go s.serve()
	port := listener.Addr().(*net.TCPAddr).Port
	return "GCODE1:" + strconv.Itoa(port) + ":" + token, nil
}

func (b *Bridge) Status(sessionID string) (origin string, pending bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s := b.sessions[sessionID]; s != nil {
		return s.origin, s.grant == 0 && time.Now().Before(s.expires)
	}
	return "", false
}

// Generation is zero until the extension has authenticated. Callers capture
// the nonzero value once per turn, never again when dispatching a tool.
func (b *Bridge) Generation(sessionID string) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s := b.sessions[sessionID]; s != nil {
		return s.grant
	}
	return 0
}

func (b *Bridge) Release(sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s := b.sessions[sessionID]; s != nil {
		s.closeLocked()
	}
}

func (b *Bridge) Shutdown() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.sessions {
		s.closeLocked()
	}
	b.sessions = nil
}

func (s *binding) expire() {
	s.bridge.mu.Lock()
	defer s.bridge.mu.Unlock()
	if s.grant == 0 {
		s.closeLocked()
	}
}

func (s *binding) release() {
	s.bridge.mu.Lock()
	defer s.bridge.mu.Unlock()
	s.closeLocked()
}

func (s *binding) closeLocked() {
	if s.bridge.sessions[s.sessionID] != s {
		return
	}
	delete(s.bridge.sessions, s.sessionID)
	s.timer.Stop()
	s.token = ""
	if s.pending != nil {
		s.pending.stopCancel()
		s.pending = nil
	}
	close(s.done)
	s.listener.Close()
	if s.socket != nil {
		s.socket.Close()
	}
}

func (s *binding) serve() {
	server := http.Server{
		Handler: s, ConnState: s.trackSocket, ErrorLog: log.New(io.Discard, "", 0),
		ReadHeaderTimeout: helloTimeout, ReadTimeout: helloTimeout, WriteTimeout: helloTimeout,
		MaxHeaderBytes: 8 << 10,
	}
	server.SetKeepAlivesEnabled(false)
	// Accept ends when hello consumes the invitation. A live WebSocket
	// outlasts the HTTP listener and owns its own read loop.
	if server.Serve(s.listener) != nil {
		s.expire()
	}
}

// LimitListener allows just one socket, including before and during hijack.
// Closing it directly also interrupts a stalled handshake or WebSocket write.
func (s *binding) trackSocket(conn net.Conn, state http.ConnState) {
	if state != http.StateNew {
		return
	}
	s.bridge.mu.Lock()
	defer s.bridge.mu.Unlock()
	if s.bridge.sessions[s.sessionID] != s || s.grant != 0 {
		conn.Close()
		return
	}
	s.socket = conn
}

func (s *binding) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	origins := r.Header.Values("Origin")
	_, hasCookie := r.Header["Cookie"]
	if r.Method != http.MethodGet || r.Host != s.listener.Addr().String() || r.RequestURI != "/v1/tab" ||
		len(origins) != 1 || origins[0] != s.bridge.extension || hasCookie ||
		r.ContentLength != 0 || r.Header.Get("Sec-WebSocket-Protocol") != "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	websocket.Server{Handler: s.handle}.ServeHTTP(w, r)
}

func (s *binding) authorize(ws *websocket.Conn, h hello) bool {
	b := s.bridge
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sessions[s.sessionID] != s || s.grant != 0 || !time.Now().Before(s.expires) ||
		subtle.ConstantTimeCompare([]byte(s.token), []byte(h.Token)) != 1 {
		return false
	}
	s.timer.Stop()
	s.token = ""
	s.listener.Close()
	b.nextGrant++
	s.grant, s.ws, s.origin = b.nextGrant, ws, h.Origin
	return true
}
