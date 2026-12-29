package relaydial

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote"
	"gcode/internal/testenv/relaytest"
)

func TestRelayResumesThroughSameHostAfterNetworkChange(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	fixture := relaytest.New(t)
	certificate, _ := relaytest.Certificate(t, "desktop-host.example")
	handler := hostHandler(t, fixture)
	arrivals := make(chan string, 8)
	fixture.Serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/events" {
			select {
			case arrivals <- r.Header.Get("Last-Event-ID"):
			case <-r.Context().Done():
				return
			}
		}
		handler.ServeHTTP(w, r)
	}), certificate, handler)
	target, err := contracts.ParseTarget(fixture.Address(t, certificate))
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(target, fixture.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	events, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if i > 0 {
			client.NetworkChanged()
		}
		select {
		case cursor := <-arrivals:
			if (cursor == "") != (i == 0) {
				t.Fatalf("request %d: cursor=%q", i, cursor)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		for {
			select {
			case e, ok := <-events:
				if !ok {
					t.Fatal("subscription ended")
				}
				if e.Kind != contracts.EventSnapshot {
					continue
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			break
		}
		data, err := client.Screen(ctx, remote.ScreenAction{Action: "frame"})
		if err != nil || !bytes.Equal(data, bytes.Repeat([]byte("pixel"), 100000)) {
			t.Fatalf("frame %d bytes: %v", len(data), err)
		}
	}
	if _, err := client.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
}
