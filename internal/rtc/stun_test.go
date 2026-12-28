package rtc

import (
	"context"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

// A local binding server emulates the external address observed behind NAT.
// TEST-NET-1 is only inspected in the offer and never dialed.
func TestGatherServerReflexiveCandidate(t *testing.T) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var ip net.IP
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.IsPrivate() && n.IP.To4() != nil {
			ip = n.IP.To4()
			break
		}
	}
	if ip == nil {
		t.Skip("requires a private IPv4 interface")
	}
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	var sent atomic.Bool
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := server.ReadFromUDP(buf)
			if err != nil {
				return
			}
			req := &stun.Message{Raw: buf[:n]}
			if req.Decode() != nil || req.Type != stun.BindingRequest {
				continue
			}
			resp, err := stun.Build(req, stun.BindingSuccess, &stun.XORMappedAddress{IP: net.IPv4(192, 0, 2, 10), Port: from.Port}, stun.Fingerprint)
			if err != nil {
				return
			}
			if _, err = server.WriteToUDP(resp.Raw, from); err == nil {
				sent.Store(true)
			}
		}
	}()
	p, err := newPeer("stun:" + server.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err = p.pc.CreateDataChannel(label, nil); err != nil {
		t.Fatal(err)
	}
	d, err := p.pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Type != webrtc.SDPTypeOffer {
		t.Fatal("missing offer")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	sdp, err := p.local(ctx, d)
	if err != nil || !sent.Load() || !strings.Contains(sdp, "192.0.2.10 ") || !strings.Contains(sdp, " typ srflx") {
		t.Fatalf("STUN candidate missing, reply sent=%v, error=%v", sent.Load(), err)
	}
}
