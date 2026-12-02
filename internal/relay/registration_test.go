package relay

import (
	"context"
	"errors"
	"testing"
	"time"

	"gcode/internal/remote"
)

func TestRelayRegistersMultipleIdentitiesAndIsolatesTheirGrants(t *testing.T) {
	first := newFixture(t, Limits{})
	first.dialHost(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	directory := t.TempDir()
	identity, err := remote.EnsureHostIdentity(directory)
	if err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(directory)
	if err != nil {
		t.Fatal(err)
	}
	host, err := DialHost(ctx, first.baseURL, identity, devices.RelayGrants(), DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })
	if first.server.Hub().HostCount() != 2 {
		t.Fatal("both identities must be online at the same time")
	}

	pair, err := DialPair(ctx, first.baseURL, identity.ID, DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer pair.Close()
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	device, token, err := devices.Pair(code, "First client")
	if err != nil {
		t.Fatal(err)
	}
	if err := host.SyncGrants(devices.RelayGrants()); err != nil {
		t.Fatal(err)
	}
	stream, err := DialClient(ctx, first.baseURL, identity.ID, token, DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	_, err = DialClient(ctx, first.baseURL, first.hostID, token, DialOptions{})
	var refusal *HandshakeError
	if !errors.As(err, &refusal) || refusal.Code != CodeUnauthorized {
		t.Fatalf("a different host accepted the grant: %v", err)
	}

	// An authenticated replacement publishes the current snapshot before it
	// accepts any clients, including clients that were already bound.
	reopened, err := remote.EnsureHostIdentity(directory)
	if err != nil || reopened.ID != identity.ID {
		t.Fatalf("restoring the identity: %s %v", reopened.ID, err)
	}
	replacement, err := DialHost(ctx, first.baseURL, reopened, devices.RelayGrants(), DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Close()
	client, err := DialClient(ctx, first.baseURL, identity.ID, token, DialOptions{})
	if err != nil {
		t.Fatalf("saved binding failed on the new host connection: %v", err)
	}
	defer client.Close()
	if err := devices.Revoke(device.ID); err != nil {
		t.Fatal(err)
	}
	if err := replacement.SyncGrants(devices.RelayGrants()); err != nil {
		t.Fatal(err)
	}
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	_, _, _, err = client.Receive()
	if err == nil || client.CloseCode() != closePolicyViolation {
		t.Fatalf("revoked stream remained active: close=%d err=%v", client.CloseCode(), err)
	}
	_, err = DialClient(ctx, first.baseURL, identity.ID, token, DialOptions{})
	if !errors.As(err, &refusal) || refusal.Code != CodeUnauthorized {
		t.Fatalf("revoked binding was accepted: %v", err)
	}
}
