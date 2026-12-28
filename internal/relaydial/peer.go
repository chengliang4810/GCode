package relaydial

import (
	"context"
	"crypto/tls"
	"net"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote"
	"gcode/internal/rtc"
)

// A relay remains usable during ICE checks. Only promote a channel after
// verifying the same pinned host TLS certificate as the original tunnel.
type peerRoute struct {
	target  contracts.Target
	relay   remote.DialFunc
	signal  *remote.Client
	refresh func()
	stun    string

	mu     sync.Mutex
	peer   *rtc.Peer
	cancel context.CancelFunc
	closed bool
	retry  time.Time
}

func newPeerClient(target contracts.Target, token string, relay remote.DialFunc, stun string) (*remote.Client, error) {
	signal, err := remote.NewClientVia(target.Origin, token, relay)
	if err != nil {
		return nil, err
	}
	r := &peerRoute{target: target, relay: relay, signal: signal, stun: stun}
	c, err := remote.NewClientVia(target.Origin, token, preferLAN(target, r.dial))
	if err != nil {
		_ = signal.Close()
		return nil, err
	}
	r.refresh = c.RefreshRoute
	c.ResetPeer = r.reset
	return c, nil
}

func (r *peerRoute) reset(closing bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = closing
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	if r.peer != nil {
		r.peer.Close()
		r.peer = nil
	}
	r.retry = time.Time{}
	if closing {
		_ = r.signal.Close()
	} else {
		r.signal.RefreshRoute()
	}
}

func (r *peerRoute) dial(ctx context.Context, network, address string) (net.Conn, error) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, net.ErrClosed
	}
	p := r.peer
	if p == nil && r.cancel == nil && time.Now().After(r.retry) {
		attempt, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		r.cancel = cancel
		go r.upgrade(attempt, cancel)
	}
	r.mu.Unlock()
	if p != nil {
		attempt, cancel := context.WithTimeout(ctx, 3*time.Second)
		raw, err := p.Open(attempt)
		if err == nil {
			secure, err := r.secure(attempt, raw)
			if err == nil {
				cancel()
				return secure, nil
			}
		}
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		p.Close()
	}
	return r.relay(ctx, network, address)
}

func (r *peerRoute) secure(ctx context.Context, c net.Conn) (net.Conn, error) {
	secure := tls.Client(c, hostTLSConfig(r.target))
	if err := secure.HandshakeContext(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return secure, nil
}
func (r *peerRoute) upgrade(ctx context.Context, cancel context.CancelFunc) {
	p, raw, err := rtc.Dial(ctx, r.stun, r.signal.ExchangeOffer)
	if err == nil {
		var probe net.Conn
		probe, err = r.secure(ctx, raw)
		if err == nil {
			_ = probe.Close()
		}
	}
	r.mu.Lock()
	expired := ctx.Err()
	cancel()
	if expired == context.Canceled || r.closed {
		r.mu.Unlock()
		if p != nil {
			p.Close()
		}
		return
	}
	r.cancel = nil
	if err != nil || expired != nil {
		r.retry = time.Now().Add(time.Minute)
		r.mu.Unlock()
		if p != nil {
			p.Close()
		}
		return
	}
	r.peer = p
	r.mu.Unlock()
	r.refresh()
	<-p.Done
	r.mu.Lock()
	if r.peer != p {
		r.mu.Unlock()
		return
	}
	r.peer = nil
	r.retry = time.Now().Add(15 * time.Second)
	r.mu.Unlock()
	r.refresh()
}
