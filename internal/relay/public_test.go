package relay

import (
	"bytes"
	"context"
	"crypto/tls"
	"os"
	"testing"
	"time"

	"gcode/internal/hostauth"
	"gcode/internal/remote"
)

func TestPublicRelayRoundTrip(t *testing.T) {
	url := os.Getenv("GCODE_TEST_PUBLIC_RELAY")
	if url == "" {
		t.Skip("set GCODE_TEST_PUBLIC_RELAY for deployed relay verification")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	identity, err := hostauth.EnsureIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(dir)
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := devices.Pair(code, "temporary relay verification")
	if err != nil {
		t.Fatal(err)
	}
	options := DialOptions{TLSConfig: &tls.Config{ServerName: os.Getenv("GCODE_TEST_RELAY_SERVER_NAME"), MinVersion: tls.VersionTLS12}}
	host, err := DialHost(ctx, url, identity, devices.RelayGrants(identity.ID), options)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	client, err := DialClient(ctx, url, identity.ID, token, options)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	id := awaitStreamOpen(t, host)
	if id != client.Stream() {
		t.Fatal("stream mismatch")
	}
	input := []byte("GCode round trip")
	if err := client.Send(input); err != nil {
		t.Fatal(err)
	}
	_, got, payload, err := host.Receive()
	if err != nil || got != id || !bytes.Equal(input, payload) {
		t.Fatalf("uplink: %v", err)
	}
	if err := host.SendTo(id, payload); err != nil {
		t.Fatal(err)
	}
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _, payload, err = client.Receive()
	if err != nil || !bytes.Equal(input, payload) {
		t.Fatalf("downlink: %v", err)
	}
}
