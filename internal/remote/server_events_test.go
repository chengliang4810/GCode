package remote

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gcode/internal/contracts"
)

type liveEventService struct {
	contracts.Service
}

func (liveEventService) Subscribe(context.Context, ...string) (<-chan contracts.Event, error) {
	events := make(chan contracts.Event, 1)
	events <- contracts.Event{Kind: "snapshot", Snapshot: &contracts.Snapshot{}}
	return events, nil
}

func TestEventStreamClosesWhenDeviceIsRevoked(t *testing.T) {
	devices, token := testPairedDevices(t, ScopeAdmin)
	server, err := (Server{Core: liveEventService{}, Devices: devices}).Handler()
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
