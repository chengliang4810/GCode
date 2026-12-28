// Package rtc carries existing TLS streams over reliable ordered WebRTC channels.
package rtc

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/pion/datachannel"
	"github.com/pion/webrtc/v4"
)

const STUN = "stun:stun.cloudflare.com:3478"
const label = "gcode-tls"
const chunk = 16384

type addr string

func (a addr) Network() string { return "webrtc" }
func (a addr) String() string  { return string(a) }

// SCTP returns whole messages. TLS callers may read as little as one byte.
type stream struct {
	datachannel.ReadWriteCloserDeadliner
	mu   sync.Mutex
	buf  [chunk]byte
	rest []byte
}

func (s *stream) LocalAddr() net.Addr  { return addr("local") }
func (s *stream) RemoteAddr() net.Addr { return addr("peer") }
func (s *stream) SetDeadline(t time.Time) error {
	return errors.Join(s.SetReadDeadline(t), s.SetWriteDeadline(t))
}
func (s *stream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.rest) == 0 {
		n, err := s.ReadWriteCloserDeadliner.Read(s.buf[:])
		if err != nil {
			return 0, err
		}
		s.rest = s.buf[:n]
	}
	n := copy(p, s.rest)
	s.rest = s.rest[n:]
	return n, nil
}
func (s *stream) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		size := min(len(p), chunk)
		n, err := s.ReadWriteCloserDeadliner.Write(p[:size])
		total += n
		if err != nil {
			return total, err
		}
		if n != size {
			return total, io.ErrShortWrite
		}
		p = p[n:]
	}
	return total, nil
}

type Peer struct {
	pc   *webrtc.PeerConnection
	Done chan struct{}
	once sync.Once
}

func (p *Peer) Close() {
	p.once.Do(func() { close(p.Done); go p.pc.Close() })
}
func newPeer(stun string) (*Peer, error) {
	var se webrtc.SettingEngine
	se.DetachDataChannels()
	se.EnableDataChannelBlockWrite(true)
	se.SetICETimeouts(4*time.Second, 8*time.Second, time.Second)
	se.SetSCTPMaxMessageSize(chunk)
	cfg := webrtc.Configuration{}
	if stun != "" {
		cfg.ICEServers = []webrtc.ICEServer{{URLs: []string{stun}}}
	} else {
		se.SetIncludeLoopbackCandidate(true)
	}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(cfg)
	if err != nil {
		return nil, err
	}
	p := &Peer{pc: pc, Done: make(chan struct{})}
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		switch state {
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed, webrtc.PeerConnectionStateDisconnected:
			p.Close()
		}
	})
	return p, nil
}
func (p *Peer) local(ctx context.Context, d webrtc.SessionDescription) (string, error) {
	ready := webrtc.GatheringCompletePromise(p.pc)
	if err := p.pc.SetLocalDescription(d); err != nil {
		return "", err
	}
	timer := time.NewTimer(2200 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-p.Done:
		return "", net.ErrClosed
	case <-ready:
	case <-timer.C:
	}
	desc := p.pc.LocalDescription()
	if desc == nil {
		return "", net.ErrClosed
	}
	return desc.SDP, nil
}
func (p *Peer) channel() (<-chan net.Conn, error) {
	dc, err := p.pc.CreateDataChannel(label, nil)
	if err != nil {
		return nil, err
	}
	opened := make(chan net.Conn)
	dc.OnOpen(func() {
		d, err := dc.DetachWithDeadline()
		if err != nil {
			p.Close()
			return
		}
		select {
		case opened <- &stream{ReadWriteCloserDeadliner: d}:
		case <-p.Done:
			_ = d.Close()
		}
	})
	return opened, nil
}
func (p *Peer) Open(ctx context.Context) (net.Conn, error) {
	opened, err := p.channel()
	if err != nil {
		return nil, err
	}
	return p.wait(ctx, opened)
}
func (p *Peer) wait(ctx context.Context, opened <-chan net.Conn) (net.Conn, error) {
	select {
	case c := <-opened:
		return c, nil
	case <-ctx.Done():
		p.Close()
		return nil, ctx.Err()
	case <-p.Done:
		return nil, net.ErrClosed
	}
}

func Dial(ctx context.Context, stun string, exchange func(context.Context, string) (string, error)) (*Peer, net.Conn, error) {
	p, err := newPeer(stun)
	if err != nil {
		return nil, nil, err
	}
	success := false
	defer func() {
		if !success {
			p.Close()
		}
	}()
	opened, err := p.channel()
	if err != nil {
		return nil, nil, err
	}
	offer, err := p.pc.CreateOffer(nil)
	if err != nil {
		return nil, nil, err
	}
	sdp, err := p.local(ctx, offer)
	if err != nil {
		return nil, nil, err
	}
	answer, err := exchange(ctx, sdp)
	if err != nil {
		return nil, nil, err
	}
	if err = p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		return nil, nil, err
	}
	c, err := p.wait(ctx, opened)
	if err != nil {
		return nil, nil, err
	}
	success = true
	return p, c, nil
}
