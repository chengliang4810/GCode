package remote

import (
	"context"
	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestPairingBindsOnlyTheAuthenticatedClient(t *testing.T) {
	devices, err := OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	h, err := (Server{Core: openTestHost(t), Devices: devices, Meta: HostMeta{ID: "test-host", Name: "Desktop"}}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/pair" && (r.Header.Get("Authorization") != "" || r.Header.Get(ProtocolHeader) != "") {
			t.Error("pairing carried an existing credential or protocol version")
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	paired, err := Pair(t.Context(), server.URL, nil, code, "phone")
	if err != nil {
		t.Fatal(err)
	}
	if paired.Device.ID == "" || paired.Device.Scope != hostauth.Admin || paired.HostID != "test-host" || paired.HostName != "Desktop" {
		t.Fatal("pairing did not return the established identity")
	}
	c, err := NewClient(server.URL, paired.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			list, err := c.Devices(t.Context())
			if err != nil || len(list) != 1 || list[0].ID != paired.Device.ID {
				t.Errorf("device list after pairing: %v", err)
			}
		})
	}
	if _, err := Pair(t.Context(), server.URL, nil, code, "another"); err == nil {
		t.Error("consumed code reused")
	}
	readers.Wait()
}

func TestClientRejectsPlaintextRemoteHosts(t *testing.T) {
	t.Parallel()
	token := strings.Repeat("x", 24)
	if _, err := NewClient("http://host.example:27655", token); err == nil {
		t.Fatal("plaintext remote host accepted")
	}
	if _, err := NewClient("http://127.0.0.1:27655", token); err != nil {
		t.Fatalf("loopback plaintext host rejected: %v", err)
	}
	if _, err := NewClient("https://host.example:27655", strings.Repeat("x", 8)); err == nil {
		t.Fatal("short token accepted")
	}
}

func TestReconnectBackoffIsBoundedAndResets(t *testing.T) {
	t.Parallel()
	var backoff reconnectBackoff
	if got := backoff.next(); got != 250*time.Millisecond {
		t.Fatalf("first retry = %v", got)
	}
	ceiling := time.Second / 2
	for range 100 {
		delay := backoff.next()
		if delay < ceiling/2 || delay > ceiling {
			t.Fatalf("retry %v outside [%v, %v]", delay, ceiling/2, ceiling)
		}
		ceiling = min(ceiling*2, 30*time.Second)
	}
	backoff.reset()
	if got := backoff.next(); got != 250*time.Millisecond {
		t.Fatalf("first retry after recovery = %v", got)
	}
}

func TestReconnectWaitStopsOnCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan bool, 1)
		go func() { done <- waitReconnect(ctx, make(chan struct{}), 30*time.Second) }()
		synctest.Wait()
		started := time.Now()
		cancel()
		if <-done {
			t.Fatal("canceled reconnect wait reported timer completion")
		}
		if time.Since(started) != 0 {
			t.Fatal("cancellation waited for the retry timer")
		}
	})
}

func protocolTestClient(t *testing.T, handle http.HandlerFunc) *Client {
	t.Helper()
	devices, token := testPairedDevices(t, hostauth.Admin)
	server := Server{Devices: devices}
	mux := http.NewServeMux()
	mux.Handle("GET /v1/snapshot", handle)
	mux.Handle("GET /v1/events", handle)
	host := httptest.NewServer(server.authorize(mux))
	t.Cleanup(host.Close)
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestSubscriptionResumesFromLastCompleteEvent(t *testing.T) {
	for _, failure := range []string{"truncated", "unavailable"} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
			var attempts atomic.Int32
			var last time.Time
			var lock sync.Mutex
			client := protocolTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				attempt := attempts.Add(1)
				now := time.Now()
				lock.Lock()
				elapsed := now.Sub(last)
				last = now
				lock.Unlock()
				if attempt > 1 {
					if cursor := r.Header.Get("Last-Event-ID"); cursor != "host:7" {
						t.Errorf("retry %d used cursor %q", attempt, cursor)
					}
					if elapsed < 240*time.Millisecond {
						t.Errorf("retried immediately after %v", elapsed)
					}
				}
				if attempt == 2 || attempt == 3 {
					if failure == "unavailable" {
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "id: host:8\ndata: {\"kind\":\"snapshot\",\"snapshot\":")
					return
				}
				frames := make(chan contracts.Event, 1)
				frames <- contracts.Event{Kind: contracts.EventSnapshot, Sequence: 7, Revision: 1, Snapshot: &contracts.Snapshot{Revision: 1}}
				if attempt == 1 {
					close(frames)
				}
				Server{}.writeEvents(w, r, "host", nil, frames, nil)
			})
			events, err := client.Subscribe(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			next := streamEvents(t, events)
			for _, want := range []contracts.EventKind{contracts.EventSnapshot, contracts.EventConnectionDisconnected, contracts.EventConnectionConnected, contracts.EventSnapshot} {
				if got := next().Kind; got != want {
					t.Fatalf("got %q, want %q", got, want)
				}
			}
			if err := client.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case e, ok := <-events:
				if ok {
					t.Fatalf("event after close: %s", e.Kind)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Client.Close did not end subscription")
			}
			if attempts.Load() != 4 {
				t.Fatalf("attempts=%d", attempts.Load())
			}
		})
	}
}
