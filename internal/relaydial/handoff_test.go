package relaydial

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

// Use two real TLS listeners with the same host key. Only the forwarding
// hop is simulated. The previous route stays live until the client retires it.
func TestLiveLANFallbackAndReturn(t *testing.T) {
	var unavailable atomic.Bool
	type arrival struct{ route, cursor string }
	arrivals := make(chan arrival, 8)
	handler := func(route string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			arrivals <- arrival{route, r.Header.Get("Last-Event-ID")}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "id: host:7\ndata: {\"kind\":\"snapshot\",\"snapshot\":{}}\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	}
	lan := httptest.NewUnstartedServer(handler("lan"))
	lan.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		if unavailable.Load() {
			return nil, errors.New("wifi lost")
		}
		return nil, nil
	}}
	lan.StartTLS()
	defer lan.Close()
	via := httptest.NewTLSServer(handler("relay"))
	defer via.Close()
	pin := sha256.Sum256(lan.Certificate().RawSubjectPublicKeyInfo)
	target := contracts.Target{LANAddress: lan.Listener.Addr().String(), HostSPKI: hex.EncodeToString(pin[:]), ServerName: "relay.example"}
	fallback := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return direct(target)(ctx, "tcp", via.Listener.Addr().String())
	}
	client, err := remote.NewClientVia("https://relay.example", "test-device-token-long-enough", preferLAN(target, fallback))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	events, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []arrival{{"lan", ""}, {"relay", "host:7"}, {"lan", "host:7"}} {
		if i > 0 {
			unavailable.Store(i == 1)
			client.NetworkChanged()
		}
		select {
		case got := <-arrivals:
			if got != want {
				t.Fatalf("got %+v want %+v", got, want)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		for {
			e, ok := <-events
			if !ok {
				t.Fatal("subscription ended")
			}
			if e.Kind == contracts.EventSnapshot {
				break
			}
		}
	}
}
