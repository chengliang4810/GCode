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
