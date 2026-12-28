package rtc

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

type Listener struct {
	stun     string
	incoming chan net.Conn
	done     chan struct{}
	once     sync.Once
	slots    chan struct{}
}

func NewListener(stun string) *Listener {
	return &Listener{stun: stun, incoming: make(chan net.Conn), done: make(chan struct{}), slots: make(chan struct{}, 16)}
}
func (l *Listener) Addr() net.Addr { return addr("gcode") }
func (l *Listener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *Listener) Accept() (net.Conn, error) {
	select {
	case <-l.done:
		return nil, net.ErrClosed
	case c := <-l.incoming:
		return c, nil
	}
}

func (l *Listener) Answer(ctx context.Context, revoked <-chan struct{}, offer string) (string, error) {
	select {
	case <-l.done:
		return "", net.ErrClosed
	case l.slots <- struct{}{}:
	default:
		return "", errors.New("peer limit")
	}
	p, err := newPeer(l.stun)
	if err != nil {
		<-l.slots
		return "", err
	}
	var active atomic.Int32
	ready := make(chan struct{})
	var once sync.Once
	go func() {
		defer func() { p.Close(); <-l.slots }()
		timer := time.NewTimer(15 * time.Second)
		defer timer.Stop()
		select {
		case <-l.done:
		case <-revoked:
		case <-p.Done:
		case <-timer.C:
		case <-ready:
			select {
			case <-l.done:
			case <-revoked:
			case <-p.Done:
			}
		}
	}()
	p.pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != label || !dc.Ordered() || dc.MaxRetransmits() != nil || dc.MaxPacketLifeTime() != nil || active.Add(1) > 8 {
			p.Close()
			return
		}
		dc.OnOpen(func() {
			d, err := dc.DetachWithDeadline()
			if err != nil {
				p.Close()
				return
			}
			once.Do(func() { close(ready) })
			c := &tracked{Conn: &stream{ReadWriteCloserDeadliner: d}, active: &active}
			select {
			case l.incoming <- c:
			case <-p.Done:
				_ = c.Close()
			}
		})
	})
	if err = p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		p.Close()
		return "", err
	}
	answer, err := p.pc.CreateAnswer(nil)
	if err != nil {
		p.Close()
		return "", err
	}
	sdp, err := p.local(ctx, answer)
	if err != nil {
		p.Close()
	}
	return sdp, err
}

type tracked struct {
	net.Conn
	active *atomic.Int32
	once   sync.Once
}

func (c *tracked) Close() error {
	c.once.Do(func() { c.active.Add(-1) })
	return c.Conn.Close()
}

func (l *Listener) Serve(ctx context.Context, server *http.Server, config *tls.Config) {
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	defer l.Close()
	_ = server.Serve(tls.NewListener(l, config.Clone()))
}
