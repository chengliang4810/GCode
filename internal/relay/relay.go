package relay

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"gcode/internal/remote"
)

// pingInterval is how often the relay pings a quiet peer. A NAT in front of the
// host drops idle mappings quickly; thirty seconds keeps the mapping warm
// without turning the relay into a chatty process.
const pingInterval = 30 * time.Second

// Limits are the relay's per-process ceilings. The zero value is not usable:
// call DefaultLimits and override only what a test needs to shrink.
type Limits struct {
	MaxFrameBytes     int
	MaxQueuedFrames   int
	MaxQueuedBytes    int
	MaxStreamsPerHost int
	MaxHosts          int
}

// DefaultLimits returns the values documented in protocol.go.
func DefaultLimits() Limits {
	return Limits{
		MaxFrameBytes:     MaxFrameBytes,
		MaxQueuedFrames:   MaxQueuedFrames,
		MaxQueuedBytes:    MaxQueuedBytes,
		MaxStreamsPerHost: MaxStreamsPerHost,
		MaxHosts:          MaxHosts,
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
	if l.MaxStreamsPerHost <= 0 {
		l.MaxStreamsPerHost = defaults.MaxStreamsPerHost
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
	hub    *Hub
	id     string
	role   string
	hostID string
	pair   bool
	origin string
	conn   *wsConn
	out    chan outFrame
	queued atomic.Int64
	// closing is set before the closing frame is queued, so a late send cannot
	// slip a payload in behind the close.
	closing atomic.Bool
	once    sync.Once
	// done closes when close is requested; finished when the writer has written
	// everything and exited. The two are separate so a caller can wait for the
	// peer's last bytes without racing the writer.
	done     chan struct{}
	finished chan struct{}
}

func newPeer(hub *Hub, id, role, hostID string, conn *wsConn, limits Limits) *peer {
	return &peer{
		hub:    hub,
		id:     id,
		role:   role,
		hostID: hostID,
		conn:   conn,
		out:      make(chan outFrame, limits.MaxQueuedFrames),
		done:     make(chan struct{}),
		finished: make(chan struct{}),
	}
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
			if err := p.conn.WriteMessage(frame.opcode, frame.payload); err != nil {
				_ = p.conn.WriteClose(closeGoingAway, "write failed")
				return
			}
		case <-ticker.C:
			if err := p.conn.WriteMessage(opPing, nil); err != nil {
				_ = p.conn.WriteClose(closeGoingAway, "keepalive failed")
				return
			}
		}
	}
}

// send queues one frame. It refuses to grow without bound: a peer that cannot
// drain MaxQueuedBytes or MaxQueuedFrames is closed with 1013, because keeping
// the bytes would cost the relay memory it does not need to hold.
func (p *peer) send(opcode byte, payload []byte) bool {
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
		p.close(closeTryAgainLater, CodeQueueOverflow)
		return false
	}
	select {
	case p.out <- outFrame{opcode: opcode, payload: payload}:
		return true
	default:
		p.queued.Add(-int64(len(payload)))
		p.close(closeTryAgainLater, CodeQueueOverflow)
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
		p.closing.Store(true)
		select {
		case p.out <- outFrame{closing: true, code: code, reason: reason}:
		default:
			// The queue is full, which already means a slow consumer. Waiting
			// for it to drain would let the relay hold the bytes; cut it off the
			// same way an overflow does.
			_ = p.conn.WriteClose(closeTryAgainLater, CodeQueueOverflow)
		}
		close(p.done)
	})
}

// Hub owns the routing table. It holds at most one live connection per host id
// and MaxStreamsPerHost streams per host.
type Hub struct {
	mu      sync.Mutex
	hosts   map[string]*peer
	streams map[string]*peer
	limits  Limits
	closed  bool
	frames  atomic.Int64
	// paired remembers devices a host announced over its own connection. It is
	// the answer to "the relay's copied device table cannot know about a device
	// that paired a second ago".
	paired *pairedRegistry
}

// NewHub returns an empty routing table.
func NewHub(limits Limits) *Hub {
	return &Hub{
		hosts:   make(map[string]*peer),
		streams: make(map[string]*peer),
		limits:  limits.normalize(),
		paired:  newPairedRegistry(),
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
func (h *Hub) serveHost(conn *wsConn, hostID string) {
	p := newPeer(h, hostID, "host", hostID, conn, h.limits)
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
			// 宿主用 stream{op:close} 主动收尾一条流：把它变成对客户端连接的
			// 正常关闭，客户端才能在握手层看到 close 而不是一直等字节。
			// 宿主也会用 type=device 通告它刚配对出来的设备：那条连接已经用
			// admin 令牌认证过，所以中继接受这条通告，而它带来的只是哈希。
			var control controlFrame
			if json.Unmarshal(frame, &control) != nil {
				continue
			}
			switch {
			case control.Type == controlStream && control.Op == controlStreamShut:
				if client := h.takeClient(control.Stream); client != nil {
					client.close(closeNormal, "host closed the stream")
				}
			case control.Type == controlDevice:
				h.paired.add(remote.Device{
					ID:    control.DeviceID,
					Scope: remote.Scope(control.Scope),
				}, control.TokenHash)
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
		client := h.client(stream)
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
		if !client.send(opBinary, frame) {
			// The client queue overflowed and closed itself; the host learns
			// about it from the stream close notification.
			continue
		}
	}
}

// serveClient registers one client stream against a host and forwards frames
// upstream. It blocks until the connection ends.
func (h *Hub) serveClient(conn *wsConn, hostID string) {
	h.serveStream(conn, hostID, false, "")
}

// servePair serves the one unauthenticated stream a new device uses for the
// host's pairing exchange. The relay cannot read the request inside the tunnel,
// so the restriction lives where the plaintext is: the host serves only
// POST /v1/pair on a stream marked pair and refuses everything else. What the
// relay enforces here is the shape and the rate: one stream at a time per host,
// no device table lookup, and the origin the host counts attempts against.
func (h *Hub) servePair(conn *wsConn, hostID, origin string) {
	h.serveStream(conn, hostID, true, origin)
}

// serveStream is the single body both client kinds share. A pair stream differs
// in three places only: its accounting slot, the flag it carries to the host, and
// the fact that no token was ever checked for it.
func (h *Hub) serveStream(conn *wsConn, hostID string, pair bool, origin string) {
	streamID, ok := h.newStreamID()
	if !ok {
		_ = conn.WriteClose(closeTryAgainLater, "could not allocate a stream id")
		return
	}
	p := newPeer(h, streamID, "client", hostID, conn, h.limits)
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
		host := h.host(hostID)
		if host == nil {
			p.sendControl(controlFrame{
				Type:    controlError,
				Code:    CodeHostOffline,
				Message: "the target host is offline",
			})
			return
		}
		h.frames.Add(1)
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
		if stream.hostID == p.id {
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
	if h.hosts[p.hostID] == nil {
		return false
	}
	limit := h.limits.MaxStreamsPerHost
	if p.pair {
		limit = MaxPairStreamsPerHost
	}
	attached := 0
	for _, stream := range h.streams {
		if stream.hostID == p.hostID && stream.pair == p.pair {
			attached++
		}
	}
	if attached >= limit {
		return false
	}
	h.streams[p.id] = p
	return true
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
	host := h.host(p.hostID)
	if host == nil {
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

func (h *Hub) client(id string) *peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.streams[id]
}

// takeClient removes a client stream from the routing table and returns it.
// The host uses it when it finishes a stream itself: the client connection is
// closed once, and the later unregister from serveClient finds nothing to drop.
func (h *Hub) takeClient(id string) *peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	client := h.streams[id]
	if client != nil {
		delete(h.streams, id)
	}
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
