package relay

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"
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
type outFrame struct {
	opcode  byte
	payload []byte
}

// peer is one side of a forwarded pair: a host connection or a client stream.
type peer struct {
	hub    *Hub
	id     string
	role   string
	hostID string
	conn   *wsConn
	out    chan outFrame
	queued atomic.Int64
	once   sync.Once
	done   chan struct{}
}

func newPeer(hub *Hub, id, role, hostID string, conn *wsConn, limits Limits) *peer {
	return &peer{
		hub:    hub,
		id:     id,
		role:   role,
		hostID: hostID,
		conn:   conn,
		out:    make(chan outFrame, limits.MaxQueuedFrames),
		done:   make(chan struct{}),
	}
}

// run is the single writer for this peer. It drains the queue and keeps the
// link warm with pings; any write failure ends the peer.
func (p *peer) run() {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-p.done:
			return
		case frame := <-p.out:
			p.queued.Add(-int64(len(frame.payload)))
			if err := p.conn.WriteMessage(frame.opcode, frame.payload); err != nil {
				p.close(closeGoingAway, "write failed")
				return
			}
		case <-ticker.C:
			if err := p.conn.WriteMessage(opPing, nil); err != nil {
				p.close(closeGoingAway, "keepalive failed")
				return
			}
		}
	}
}

// send queues one frame. It refuses to grow without bound: a peer that cannot
// drain MaxQueuedBytes or MaxQueuedFrames is closed with 1013, because keeping
// the bytes would cost the relay memory it does not need to hold.
func (p *peer) send(opcode byte, payload []byte) bool {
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

// close ends the peer exactly once, telling the other side why.
func (p *peer) close(code int, reason string) {
	p.once.Do(func() {
		close(p.done)
		_ = p.conn.WriteClose(code, reason)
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
type Stats struct {
	Hosts   int   `json:"hosts"`
	Streams int   `json:"streams"`
	Frames  int64 `json:"frames"`
}

// Stats returns a snapshot of the routing table.
func (h *Hub) Stats() Stats {
	h.mu.Lock()
	defer h.mu.Unlock()
	return Stats{Hosts: len(h.hosts), Streams: len(h.streams), Frames: h.frames.Load()}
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
			var control controlFrame
			if json.Unmarshal(frame, &control) != nil {
				continue
			}
			if control.Type == controlStream && control.Op == controlStreamShut {
				if client := h.takeClient(control.Stream); client != nil {
					client.close(closeNormal, "host closed the stream")
				}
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
	streamID, ok := h.newStreamID()
	if !ok {
		_ = conn.WriteClose(closeTryAgainLater, "could not allocate a stream id")
		return
	}
	p := newPeer(h, streamID, "client", hostID, conn, h.limits)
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
// connection itself is checked by the HTTP layer before the upgrade.
func (h *Hub) registerStream(p *peer) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	if h.hosts[p.hostID] == nil {
		return false
	}
	attached := 0
	for _, stream := range h.streams {
		if stream.hostID == p.hostID {
			attached++
		}
	}
	if attached >= h.limits.MaxStreamsPerHost {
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
	host.sendControl(controlFrame{Type: controlStream, Op: op, Stream: p.id})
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

// StreamsFor reports how many client streams are attached to one host.
func (h *Hub) StreamsFor(hostID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	attached := 0
	for _, stream := range h.streams {
		if stream.hostID == hostID {
			attached++
		}
	}
	return attached
}
