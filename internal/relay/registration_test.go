package relay

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"gcode/internal/hostauth"
	"gcode/internal/remote"
)

func TestDialHostCancellationInterruptsRegistration(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	upgraded := make(chan *wsConn, 1)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrade(w, r)
		if err != nil {
			return
		}
		upgraded <- conn
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	identity, err := hostauth.EnsureIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := DialHost(ctx, "ws://"+listener.Addr().String(), identity, nil, DialOptions{Timeout: time.Second})
		result <- err
	}()
	select {
	case conn := <-upgraded:
		defer conn.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("DialHost never reached registration")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("DialHost after cancellation = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("DialHost waited for the registration deadline after cancellation")
	}
}

func TestDialHostCancellationDoesNotCloseRegisteredConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	registered := make(chan *wsConn, 1)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrade(w, r)
		if err != nil {
			return
		}
		challenge := make([]byte, 32)
		if err := writeRegistration(conn, challenge); err != nil {
			_ = conn.Close()
			return
		}
		var proof hostProof
		if err := readRegistration(conn, &proof); err != nil {
			_ = conn.Close()
			return
		}
		if err := writeRegistration(conn, controlFrame{Type: controlReady}); err != nil {
			_ = conn.Close()
			return
		}
		registered <- conn
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	identity, err := hostauth.EnsureIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	host, err := DialHost(ctx, "ws://"+listener.Addr().String(), identity, nil, DialOptions{Timeout: time.Second})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer host.Close()
	serverConn := <-registered
	defer serverConn.Close()
	cancel()

	// The context belonged to registration only. Once DialHost handed the
	// connection to its caller, cancellation must not close that connection.
	if err := writeRegistration(serverConn, controlFrame{Type: controlGrants}); err != nil {
		t.Fatalf("server write after registration cancellation: %v", err)
	}
	if err := host.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	frame, err := host.ReceiveControl()
	if err != nil {
		t.Fatalf("host connection closed after registration handoff: %v", err)
	}
	if frame.Type != controlGrants {
		t.Fatalf("post-handoff frame type = %q, want grants", frame.Type)
	}
}

func TestRelayRegistersMultipleIdentitiesAndIsolatesTheirGrants(t *testing.T) {
	first := newFixture(t, Limits{})
	first.dialHost(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	directory := t.TempDir()
	identity, err := hostauth.EnsureIdentity(directory)
	if err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(directory)
	if err != nil {
		t.Fatal(err)
	}
	host, err := DialHost(ctx, first.baseURL, identity, devices.RelayGrants(identity.ID), DialOptions{})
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
	if err := host.SyncGrants(devices.RelayGrants(identity.ID)); err != nil {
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
	reopened, err := hostauth.EnsureIdentity(directory)
	if err != nil || reopened.ID != identity.ID {
		t.Fatalf("restoring the identity: %s %v", reopened.ID, err)
	}
	replacement, err := DialHost(ctx, first.baseURL, reopened, devices.RelayGrants(identity.ID), DialOptions{})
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
	if err := replacement.SyncGrants(devices.RelayGrants(identity.ID)); err != nil {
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
