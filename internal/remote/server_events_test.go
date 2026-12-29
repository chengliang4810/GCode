package remote

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gcode/internal/hostauth"
)

func TestEventStreamClosesWhenDeviceIsRevoked(t *testing.T) {
	devices, token := testPairedDevices(t, hostauth.Admin)
	server, err := (Server{Core: openTestHost(t), Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(server)
	defer host.Close()
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	response, err := client.requestWithCursor(ctx, http.MethodGet, "/v1/events", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("initial event: %v", err)
		}
		if line == "\n" {
			break
		}
	}
	if err := devices.Revoke(devices.List()[0].ID); err != nil {
		t.Fatal(err)
	}
	if n, err := io.Copy(io.Discard, reader); n != 0 || err != nil {
		t.Fatalf("waiting for stream EOF: %d more bytes, %v", n, err)
	}
}

func TestDevicePresenceTracksConcurrentSubscriptions(t *testing.T) {
	devices, token := testPairedDevices(t, hostauth.Admin)
	changes := make(chan struct{}, 4)
	devices.NotifyChanges(changes)
	handler, err := (Server{Core: openTestHost(t), Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := client.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
	if devices.List()[0].Online || len(changes) != 0 {
		t.Fatal("a short request appeared as a live session")
	}
	open := func() io.ReadCloser {
		t.Helper()
		stream, err := client.requestWithCursor(ctx, http.MethodGet, "/v1/events", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		return stream.Body
	}
	expect := func(online bool) {
		t.Helper()
		select {
		case <-changes:
			if devices.List()[0].Online != online {
				t.Fatalf("expected online=%t", online)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	first := open()
	expect(true)
	second := open()
	first.Close()
	if !devices.List()[0].Online || len(changes) != 0 {
		t.Fatal("additional subscription triggered a presence change")
	}
	second.Close()
	expect(false)
	if len(changes) != 0 {
		t.Fatal("unexpected extra presence changes")
	}
}
