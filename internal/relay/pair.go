package relay

// 配对通道：新设备还没有令牌，而中继的客户端路由按令牌鉴权。这一条是唯一的
// 例外——没有 Authorization、每宿主同时只一条、按来源限速。
//
// 中继在隧道里看不到明文，所以"只能配对"不是中继检查请求行得到的：它把流标记
// 成 pair 交给宿主，宿主在 TLS 之内只服务 POST /v1/pair，其它路径一律 403。
// 中继负责的是另一半天平：谁能进来、进来几次、能占几条。
//
// 令牌仍然只有宿主签发；配对码仍然只有宿主认。中继既看不到码，也无法伪造令牌。

import (
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// PairLimits bounds the unauthenticated route. Both windows are counted per
// relay process: the per-origin one stops one address from hammering the host,
// the global one stops a distributed attempt from doing the same with many.
type PairLimits struct {
	// PerOrigin is how many pairing streams one client address may open in
	// Window. A person pairs once; six leaves room for retries and a changed
	// address without turning the route into a fuzz target.
	PerOrigin int
	// Global is how many pairing streams the whole relay may open in Window.
	Global int
	// Window is the rolling window both counters use.
	Window time.Duration
}

// DefaultPairLimits returns the values documented in docs/relay.md.
func DefaultPairLimits() PairLimits {
	return PairLimits{PerOrigin: 6, Global: 30, Window: time.Minute}
}

func (l PairLimits) normalize() PairLimits {
	defaults := DefaultPairLimits()
	if l.PerOrigin <= 0 {
		l.PerOrigin = defaults.PerOrigin
	}
	if l.Global <= 0 {
		l.Global = defaults.Global
	}
	if l.Window <= 0 {
		l.Window = defaults.Window
	}
	return l
}

// pairGate is the rolling window for pairing streams. It is deliberately small
// and in-memory: the route exists for a person holding a code, and an operator
// who needs more can restart the relay rather than reconfigure a quota.
type pairGate struct {
	mu      sync.Mutex
	limits  PairLimits
	origins map[string][]time.Time
	all     []time.Time
	now     func() time.Time
}

func newPairGate(limits PairLimits) *pairGate {
	return &pairGate{
		limits:  limits.normalize(),
		origins: make(map[string][]time.Time),
		now:     time.Now,
	}
}

// allow records one attempt and reports whether it fits the window. The reason
// is empty when it does; otherwise it is the sentence the handshake answers with.
func (g *pairGate) allow(origin string) (bool, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	cutoff := now.Add(-g.limits.Window)
	g.all = trimBefore(g.all, cutoff)
	if len(g.all) >= g.limits.Global {
		return false, g.limits.Window - now.Sub(g.all[0])
	}
	if origin != "" {
		seen := trimBefore(g.origins[origin], cutoff)
		if len(seen) >= g.limits.PerOrigin {
			g.origins[origin] = seen
			return false, g.limits.Window - now.Sub(seen[0])
		}
		seen = append(seen, now)
		g.origins[origin] = seen
	}
	g.all = append(g.all, now)
	return true, 0
}

// trimBefore drops timestamps that fell out of the window. The map is bounded by
// the per-origin cap: an origin that never retries is pruned when its next
// attempt arrives, and the global window keeps working when that never happens.
func trimBefore(times []time.Time, cutoff time.Time) []time.Time {
	kept := times[:0]
	for _, at := range times {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	return kept
}

// handlePair upgrades a pairing stream. It is the only route that accepts a
// connection without a device token: a brand-new device has none yet, and the
// host's pairing code is what turns one into a device.
//
// Everything the relay itself can check is checked here: the host id is this
// relay's, the host is online, no other pairing stream is open for it, and this
// client address has not exceeded its attempt window. What runs inside the
// tunnel is the host's business and the host refuses everything but POST
// /v1/pair.
func (s *Server) handlePair(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Query().Get("host")
	if host != s.hostID {
		s.logger.Printf("relay refused a pairing stream from %s: host id does not match", r.RemoteAddr)
		writeError(w, http.StatusNotFound, CodeUnknownHost, "this relay does not serve that host id")
		return
	}
	if !s.hub.HasHost(host) {
		writeError(w, http.StatusServiceUnavailable, CodeHostOffline, "the target host is not connected to the relay")
		return
	}
	if s.hub.PairsFor(host) >= MaxPairStreamsPerHost {
		writeError(w, http.StatusTooManyRequests, CodeTooManyPairs, "another pairing request is running for this host; finish it or try again shortly")
		return
	}
	origin := pairOrigin(r.RemoteAddr)
	if allowed, retryAfter := s.pairs.allow(origin); !allowed {
		s.logger.Printf("relay refused a pairing stream from %s: attempt window exceeded", r.RemoteAddr)
		if retryAfter > 0 {
			w.Header().Set("Retry-After", retryAfterSeconds(retryAfter))
		}
		writeError(w, http.StatusTooManyRequests, CodeTooManyPairs, "too many pairing requests from this address; only the host's pairing code can allow one")
		return
	}
	conn, err := upgrade(w, r)
	if err != nil {
		s.logger.Printf("relay pairing upgrade failed from %s: %v", r.RemoteAddr, err)
		writeError(w, http.StatusBadRequest, CodeUpgradeFailed, "websocket upgrade failed: "+err.Error())
		return
	}
	// The catch-up window starts here: the host announces the new device before
	// it answers, but that frame and the device's next connection travel on
	// different connections.
	s.hub.paired.notePairing()
	s.logger.Printf("relay pairing stream opened: host=%s from=%s", s.hostID, origin)
	s.hub.servePair(conn, s.hostID, origin)
	s.logger.Printf("relay pairing stream closed: host=%s from=%s", s.hostID, origin)
}

// pairOrigin is the address a pairing attempt is counted against and the host is
// told about. It is the socket's own remote address, never a header.
func pairOrigin(remote string) string {
	if host, _, err := net.SplitHostPort(remote); err == nil {
		return host
	}
	return remote
}

// retryAfterSeconds rounds a wait up: a Retry-After of "0" would invite the same
// client to retry immediately.
func retryAfterSeconds(wait time.Duration) string {
	seconds := int(wait / time.Second)
	if wait%time.Second != 0 {
		seconds++
	}
	if seconds < 1 {
		seconds = 1
	}
	return strconv.Itoa(seconds)
}
