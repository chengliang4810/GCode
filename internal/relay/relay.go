package relay

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"golang.org/x/time/rate"
	"sync"
	"sync/atomic"
	"time"

	"gcode/internal/hostauth"
)

// pingInterval is how often the relay pings a quiet peer. A NAT in front of the
// host drops idle mappings quickly; thirty seconds keeps the mapping warm
// without turning the relay into a chatty process.
const pingInterval = 30 * time.Second

// pongTimeout is how long the relay waits for the pong that answers its ping.
// A phone that vanished behind a dead NAT mapping keeps its socket on the
// relay's side: writes still succeed into the kernel buffer while nothing
// reads the other end. Without this watch the stale stream stays registered
// until a write finally fails, and through a relay its slots are the ones a
// reconnecting phone needs. Two missed pings are a dead peer.
const pongTimeout = 2 * pingInterval

// Limits are the relay's per-process ceilings. The zero value is not usable:
// call DefaultLimits and override only what a test needs to shrink.
type Limits struct {
	HostBytesPerSecond  int
	MaxFrameBytes       int
	MaxQueuedFrames     int
	MaxQueuedBytes      int
	MaxStreamsPerDevice int
	MaxHosts            int
}

// DefaultLimits returns the values documented in protocol.go.
func DefaultLimits() Limits {
	return Limits{
		MaxFrameBytes:       MaxFrameBytes,
		MaxQueuedFrames:     MaxQueuedFrames,
		MaxQueuedBytes:      MaxQueuedBytes,
		MaxStreamsPerDevice: MaxStreamsPerDevice,
		MaxHosts:            MaxHosts,
	}
}

// normalize fills in any zero field so a partially populated Limits cannot turn
// into an unbounded queue.
func (l Limits) normalize() Limits {
	defaults := DefaultLimits()
	if l.MaxFrameBytes <= 0 {
		l.MaxFrameBytes = defaults.MaxFrameBytes
	}
	if l.MaxQueuedFrames <= 0 {
		l.MaxQueuedFrames = defaults.MaxQueuedFrames
	}
	if l.MaxQueuedBytes <= 0 {
		l.MaxQueuedBytes = defaults.MaxQueuedBytes
	}
	if l.MaxStreamsPerDevice <= 0 {
		l.MaxStreamsPerDevice = defaults.MaxStreamsPerDevice
	}
	if l.MaxHosts <= 0 {
		l.MaxHosts = defaults.MaxHosts
	}
	return l
}

// outFrame is one queued write. Control frames are text, forwarded payloads are
// binary; keeping the opcode with the bytes is what lets the write loop stay
// ignorant of the relay's own message types.
//
// A closing frame is the last thing a peer's writer sends: it asks for the close
// handshake instead of carrying payload. Routing the close through the same
// queue is what keeps a response that was already released to the queue from
// being cut off by the close - a client that reads a close before its answer
// sees a truncated connection instead of an answer.
type outFrame struct {
	opcode  byte
	payload []byte
	closing bool
	code    int
	reason  string
}

// peer is one side of a forwarded pair: a host connection or a client stream.
// pair marks the unauthenticated stream a new device uses to reach the host's
// pairing exchange; origin is the client address the relay saw, kept only for
// that stream so the host can rate-limit the pairing attempts it actually
// receives.
type peer struct {
	bandwidth *rate.Limiter
	hub       *Hub
	id        string
	role      string
	hostID    string
	hostPeer  *peer
	grants    grantRegistry
	tokenHash string
	pair      bool
	origin    string
	conn      *wsConn
	out       chan outFrame
	drained   chan struct{}
	queued    atomic.Int64
	// sendMu makes the closing transition and queue insertion one operation.
	// Without it, a sender can observe closing=false, then enqueue after close
	// has queued the closing frame, which silently drops that payload behind the
	// close handshake.
	sendMu sync.Mutex
	// closing is set before the closing frame is queued, so a late send cannot
	// slip a payload in behind the close.
	closing atomic.Bool
	// started is when this peer began; a pong before the first ping is not
	// possible, so the watch is measured from here.
	started time.Time
	once    sync.Once
	// done closes when close is requested; finished when the writer has written
	// everything and exited. The two are separate so a caller can wait for the
	// peer's last bytes without racing the writer.
	done     chan struct{}
	finished chan struct{}
}

func newPeer(hub *Hub, id, role, hostID string, conn *wsConn, limits Limits) *peer {
	return &peer{
		hub:      hub,
		id:       id,
		role:     role,
		hostID:   hostID,
		conn:     conn,
		out:      make(chan outFrame, limits.MaxQueuedFrames),
		drained:  make(chan struct{}, 1),
		done:     make(chan struct{}),
		finished: make(chan struct{}),
		started:  time.Now(),
	}
}

// silent reports whether the peer has missed every ping long enough to be
// called gone. The clock starts at registration: the first ping leaves after
// one interval and its answer is due by the second, which is the same point a
// healthy peer would have answered twice.
func (p *peer) silent() bool {
	last := p.conn.PongAt()
	if last.IsZero() {
		last = p.started
	}
	return time.Since(last) > pongTimeout
}

// run is the single writer for this peer. It drains the queue and keeps the
// link warm with pings; any write failure ends the peer. The loop only exits
// after the queue is drained and the closing frame has been written, so a
// payload queued just before a close still reaches the peer.
func (p *peer) run() {
	defer close(p.finished)
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case frame := <-p.out:
			if frame.closing {
				_ = p.conn.WriteClose(frame.code, frame.reason)
				return
			}
			p.queued.Add(-int64(len(frame.payload)))
			select {
			case p.drained <- struct{}{}:
			default:
			}
			if err := p.conn.WriteMessage(frame.opcode, frame.payload); err != nil {
				_ = p.conn.WriteClose(closeGoingAway, "write failed")
				return
			}
		case <-ticker.C:
			if p.silent() {
				// The peer answered no ping since the previous one. A close
				// frame would only queue bytes nobody reads, so the socket
				// goes first and the registration is cleaned up behind it.
				_ = p.conn.Close()
				return
			}
			if err := p.conn.WriteMessage(opPing, nil); err != nil {
				_ = p.conn.WriteClose(closeGoingAway, "keepalive failed")
				return
			}
		}
	}
}

// send queues control traffic or traffic heading into the shared host socket.
// These paths cannot wait on another writer.
func (p *peer) send(opcode byte, payload []byte) bool {
	return p.sendWithin(opcode, payload, 0)
}

// forwardToClient gives the client writer a brief chance to drain a burst from
// the host. The queue limits still apply, and a stalled client has a short
// window to make room before its stream is cut off. The window is wide enough
// for a slow phone on a weak link to accept one more object: a burst that is
// already in flight should not end the stream that is still delivering it.
func (p *peer) forwardToClient(payload []byte) bool {
	return p.sendWithin(opBinary, payload, time.Second)
}

func (p *peer) sendWithin(opcode byte, payload []byte, wait time.Duration) bool {
	if len(payload) > p.hub.limits.MaxQueuedBytes {
		p.close(closeTryAgainLater, CodeQueueOverflow)
		return false
	}
	if p.trySend(opcode, payload) {
		return true
	}
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		for {
			select {
			case <-p.drained:
				if p.trySend(opcode, payload) {
					return true
				}
			case <-p.done:
				return false
			case <-p.finished:
				return false
			case <-timer.C:
				p.close(closeTryAgainLater, CodeQueueOverflow)
				return false
			}
		}
	}
	p.close(closeTryAgainLater, CodeQueueOverflow)
	return false
}

func (p *peer) trySend(opcode byte, payload []byte) bool {
	p.sendMu.Lock()
	defer p.sendMu.Unlock()
	if p.closing.Load() {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
	}
	total := p.queued.Add(int64(len(payload)))
	if total > int64(p.hub.limits.MaxQueuedBytes) {
		p.queued.Add(-int64(len(payload)))
		return false
	}
	select {
	case p.out <- outFrame{opcode: opcode, payload: payload}:
		return true
	default:
		p.queued.Add(-int64(len(payload)))
		return false
	}
}

// sendControl marshals and queues one JSON control frame.
func (p *peer) sendControl(frame controlFrame) bool {
	encoded, err := json.Marshal(frame)
	if err != nil {
		return false
	}
	return p.send(opText, encoded)
}

// close ends the peer exactly once, after everything already queued for it has
// been written. Putting the close behind the queue is what makes a fast closing
// stream safe: the host writes one response and closes the stream immediately,
// and the response must not lose the race against the close frame.
func (p *peer) close(code int, reason string) {
	p.once.Do(func() {
		p.sendMu.Lock()
		p.closing.Store(true)
		queuedClose := true
		select {
		case p.out <- outFrame{closing: true, code: code, reason: reason}:
		default:
			// The queue is full, which already means a slow consumer. Waiting
			// for it to drain would let the relay hold the bytes; cut it off the
			// same way an overflow does.
			queuedClose = false
		}
		p.sendMu.Unlock()
		if !queuedClose {
			_ = p.conn.WriteClose(closeTryAgainLater, CodeQueueOverflow)
		}
		close(p.done)
	})
}

// Hub owns the routing table. It holds at most one live connection per host id
// and MaxStreamsPerDevice streams per paired credential by default.
type Hub struct {
	mu      sync.Mutex
	hosts   map[string]*peer
	streams map[string]*peer
	limits  Limits
	closed  bool
	frames  atomic.Int64
}

// NewHub returns an empty routing table.
func NewHub(limits Limits) *Hub {
	return &Hub{
		hosts:   make(map[string]*peer),
		streams: make(map[string]*peer),
		limits:  limits.normalize(),
	}
}

// Limits returns the ceilings this hub enforces.
func (h *Hub) Limits() Limits { return h.limits }

// Stats reports the live counts for /healthz. It never touches the disk.
// Pairs counts the unauthenticated pairing streams separately: they are the one
// kind of traffic that carries no device token, so an operator needs to see them
// on their own.
type Stats struct {
	Hosts   int   `json:"hosts"`
	Streams int   `json:"streams"`
	Pairs   int   `json:"pairs"`
	Frames  int64 `json:"frames"`
}

// Stats returns a snapshot of the routing table.
func (h *Hub) Stats() Stats {
	h.mu.Lock()
	defer h.mu.Unlock()
	streams, pairs := 0, 0
	for _, stream := range h.streams {
		if stream.pair {
			pairs++
		} else {
			streams++
		}
	}
	return Stats{Hosts: len(h.hosts), Streams: streams, Pairs: pairs, Frames: h.frames.Load()}
}

// serveHost registers a host connection and forwards frames from it to the
// client stream named by each frame's prefix. It blocks until the connection
// ends.
func (h *Hub) serveHost(conn *wsConn, hostID string, grants []hostauth.RelayGrant) {
	p := newPeer(h, hostID, "host", hostID, conn, h.limits)
	if b := h.limits.HostBytesPerSecond; b > 0 {
		p.bandwidth = rate.NewLimiter(rate.Limit(b), max(b, h.limits.MaxFrameBytes))
	}
	p.grants.replace(grants)
	p.sendControl(controlFrame{Type: controlReady})
	if !h.registerHost(p) {
		_ = conn.WriteClose(closePolicyViolation, CodeTooManyHosts)
		return
	}
	go p.run()
	defer h.unregisterHost(p)
	for {
		opcode, frame, err := conn.ReadMessage(h.limits.MaxFrameBytes)
		if err != nil {
			if errors.Is(err, errTooLarge) {
				p.close(closeMessageTooBig, CodeFrameTooLarge)
			}
			return
		}
		if opcode == opText {
			if len(frame) > ControlFrameBytes {
				p.close(closeMessageTooBig, CodeFrameTooLarge)
				return
			}
			var control controlFrame
			if json.Unmarshal(frame, &control) != nil {
				continue
			}
			switch {
			case control.Type == controlStream && control.Op == controlStreamShut:
				if client := h.takeClient(p, control.Stream); client != nil {
					client.close(closeNormal, "host closed the stream")
				}
			case control.Type == controlGrants:
				if !validGrants(control.Grants) {
					p.close(closePolicyViolation, CodeUnauthorized)
					return
				}
				h.updateGrants(p, control.Grants)
			}
			continue
		}
		if opcode != opBinary {
			// Hosts only send forwarded payloads; a text frame is a mistake.
			continue
		}
		if len(frame) < StreamIDBytes {
			_ = conn.WriteClose(closeProtocolError, "forwarded frame has no stream prefix")
			return
		}
		stream := string(frame[:StreamIDBytes])
		client := h.client(p, stream)
		if client == nil {
			p.sendControl(controlFrame{
				Type:    controlError,
				Stream:  stream,
				Code:    CodeStreamUnknown,
				Message: "no client is attached to this stream",
			})
			continue
		}
		h.frames.Add(1)
		if p.bandwidth != nil && !p.bandwidth.AllowN(time.Now(), len(frame)) {
			client.close(closePolicyViolation, "host bandwidth limit")
			continue
		}
		if !client.forwardToClient(frame) {
			// The client queue overflowed and closed itself; the host learns
			// about it from the stream close notification.
			continue
		}
	}
}

// serveStream binds a client to the exact host connection authorized by HTTP.
func (h *Hub) serveStream(conn *wsConn, host *peer, tokenHash string, pair bool, origin string) {
	streamID, ok := h.newStreamID()
	if !ok {
		_ = conn.WriteClose(closeTryAgainLater, "could not allocate a stream id")
		return
	}
	p := newPeer(h, streamID, "client", host.id, conn, h.limits)
	p.hostPeer = host
	p.tokenHash = tokenHash
	p.pair = pair
	p.origin = origin
	if !h.registerStream(p) {
		_ = conn.WriteClose(closeTryAgainLater, CodeTooManyStreams)
		return
	}
	go p.run()
	h.notifyStream(p, controlStreamOpen)
	defer h.unregisterStream(p)
	p.sendControl(controlFrame{Type: controlHello, Stream: streamID})
	for {
		opcode, frame, err := conn.ReadMessage(h.limits.MaxFrameBytes)
		if err != nil {
			if errors.Is(err, errTooLarge) {
				p.close(closeMessageTooBig, CodeFrameTooLarge)
			}
			return
		}
		if opcode != opBinary {
			continue
		}
		if len(frame) < StreamIDBytes || string(frame[:StreamIDBytes]) != streamID {
			_ = conn.WriteClose(closeStreamUnknown, CodeStreamUnknown)
			return
		}
		host := p.hostPeer
		if host.closing.Load() {
			p.sendControl(controlFrame{
				Type:    controlError,
				Code:    CodeHostOffline,
				Message: "the target host is offline",
			})
			return
		}
		h.frames.Add(1)
		if host.bandwidth != nil && !host.bandwidth.AllowN(time.Now(), len(frame)) {
			_ = conn.WriteClose(closePolicyViolation, "host bandwidth limit")
			return
		}
		if !host.send(opBinary, frame) {
			return
		}
	}
}

// registerHost installs the peer, replacing an older connection for the same
// identity. A host that reconnects after a NAT timeout therefore does not have
// to wait for its stale socket to be reaped.
func (h *Hub) registerHost(p *peer) bool {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return false
	}
	previous := h.hosts[p.id]
	if previous == nil && len(h.hosts) >= h.limits.MaxHosts {
		h.mu.Unlock()
		return false
	}
	h.hosts[p.id] = p
	h.mu.Unlock()
	if previous != nil && previous != p {
		previous.close(closeReplaced, CodeReplaced)
	}
	return true
}

// unregisterHost drops a host and every stream attached to it. The streams are
// closed with 4503 so a client can distinguish "host went away" from a network
// failure.
func (h *Hub) unregisterHost(p *peer) {
	h.mu.Lock()
	if h.hosts[p.id] == p {
		delete(h.hosts, p.id)
	}
	dropped := make([]*peer, 0, len(h.streams))
	for id, stream := range h.streams {
		if stream.hostPeer == p {
			dropped = append(dropped, stream)
			delete(h.streams, id)
		}
	}
	h.mu.Unlock()
	p.close(closeGoingAway, "host disconnected")
	for _, stream := range dropped {
		stream.close(closeHostOffline, CodeHostOffline)
	}
}

// registerStream installs a client stream if its host still has room. The host
// connection itself is checked by the HTTP layer before the upgrade. Pairing
// streams have their own slot: a new phone must never be refused because the
// host's ordinary streams are full, and a flood of pair requests must never
// occupy one of them.
func (h *Hub) registerStream(p *peer) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	if h.hosts[p.hostID] != p.hostPeer || p.hostPeer.closing.Load() ||
		!p.pair && !p.hostPeer.grants.has(p.tokenHash) {
		return false
	}
	// newStreamID checks the table before the connection is fully registered,
	// so keep the final uniqueness check under this lock too. A collision must
	// refuse the new stream, never overwrite the existing peer.
	if _, taken := h.streams[p.id]; taken {
		return false
	}
	limit := h.limits.MaxStreamsPerDevice
	if p.pair {
		limit = MaxPairStreamsPerHost
	}
	if h.streamCountLocked(p.hostPeer, p.pair, p.tokenHash) >= limit {
		return false
	}
	h.streams[p.id] = p
	return true
}

func (h *Hub) deviceStreams(host *peer, tokenHash string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.streamCountLocked(host, false, tokenHash)
}

func (h *Hub) streamCountLocked(host *peer, pair bool, tokenHash string) int {
	count := 0
	for _, stream := range h.streams {
		if stream.hostPeer == host && stream.pair == pair && (pair || stream.tokenHash == tokenHash) {
			count++
		}
	}
	return count
}

// updateGrants replaces the host's authorization snapshot and closes revoked
// streams. Holding the hub lock also serializes stream admission with revocation.
func (h *Hub) updateGrants(host *peer, grants []hostauth.RelayGrant) {
	h.mu.Lock()
	host.grants.replace(grants)
	var revoked []*peer
	for id, stream := range h.streams {
		if stream.hostPeer == host && !stream.pair && !host.grants.has(stream.tokenHash) {
			delete(h.streams, id)
			revoked = append(revoked, stream)
		}
	}
	h.mu.Unlock()
	for _, stream := range revoked {
		stream.close(closePolicyViolation, CodeUnauthorized)
	}
}

// unregisterStream removes a client stream and tells the host it is gone.
func (h *Hub) unregisterStream(p *peer) {
	h.mu.Lock()
	if h.streams[p.id] == p {
		delete(h.streams, p.id)
	}
	h.mu.Unlock()
	p.close(closeNormal, "client disconnected")
	h.notifyStream(p, controlStreamShut)
}

// notifyStream sends the host a stream open/close notification. A host that is
// gone has nothing to notify, so a missing host is not an error.
func (h *Hub) notifyStream(p *peer, op string) {
	host := p.hostPeer
	if host == nil || host.closing.Load() {
		return
	}
	frame := controlFrame{Type: controlStream, Op: op, Stream: p.id}
	if p.pair {
		frame.Pair = true
		frame.Origin = p.origin
	}
	host.sendControl(frame)
}

func (h *Hub) host(id string) *peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hosts[id]
}

func (h *Hub) client(host *peer, id string) *peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	client := h.streams[id]
	if client != nil && client.hostPeer == host {
		return client
	}
	return nil
}

// takeClient removes a client stream from the routing table and returns it.
// The host uses it when it finishes a stream itself: the client connection is
// closed once, and the later unregister from serveClient finds nothing to drop.
func (h *Hub) takeClient(host *peer, id string) *peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	client := h.streams[id]
	if client == nil || client.hostPeer != host {
		return nil
	}
	delete(h.streams, id)
	return client
}

// newStreamID returns an unused 16-character hex identifier. Collisions are
// checked rather than retried blindly, so a bug in the generator cannot loop.
func (h *Hub) newStreamID() (string, bool) {
	for attempt := 0; attempt < 8; attempt++ {
		var raw [StreamIDBytes / 2]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return "", false
		}
		id := hex.EncodeToString(raw[:])
		h.mu.Lock()
		_, taken := h.streams[id]
		h.mu.Unlock()
		if !taken {
			return id, true
		}
	}
	return "", false
}

// Close shuts every peer down with 1001 and refuses new registrations.
func (h *Hub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	peers := make([]*peer, 0, len(h.hosts)+len(h.streams))
	for _, p := range h.hosts {
		peers = append(peers, p)
	}
	for _, p := range h.streams {
		peers = append(peers, p)
	}
	h.hosts = make(map[string]*peer)
	h.streams = make(map[string]*peer)
	h.mu.Unlock()
	for _, p := range peers {
		p.close(closeGoingAway, "relay is shutting down")
	}
}

// HostCount reports the number of registered host identities.
func (h *Hub) HostCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.hosts)
}

// HasHost reports whether a host is currently connected.
func (h *Hub) HasHost(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hosts[id] != nil
}

// StreamsFor reports how many client streams are attached to one host. Pairing
// streams are counted separately: the ordinary per-device ceiling must not be
// consumed by a phone that is not a device yet.
func (h *Hub) StreamsFor(hostID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	attached := 0
	for _, stream := range h.streams {
		if stream.hostID == hostID && !stream.pair {
			attached++
		}
	}
	return attached
}

// PairsFor reports how many pairing streams a host currently carries.
func (h *Hub) PairsFor(hostID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	pairs := 0
	for _, stream := range h.streams {
		if stream.hostID == hostID && stream.pair {
			pairs++
		}
	}
	return pairs
}
