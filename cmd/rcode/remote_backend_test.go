package main

import "testing"

// TestOpenRemoteBackendAcceptsBothAddressShapes pins the desktop entry decision:
// the saved address decides how the host is reached, and both shapes are
// accepted. The relay path is only exercised for construction here; the tunnel
// itself is covered in internal/relaydial.
func TestOpenRemoteBackendAcceptsBothAddressShapes(t *testing.T) {
	token := "test-only-token-value-0000000000"
	for _, address := range []string{
		"wss://relay.example:27656#host-id",
		"https://host.example:27655",
	} {
		backend, err := openRemoteBackend(address, token, "")
		if err != nil {
			t.Fatalf("open %q: %v", address, err)
		}
		if err := backend.Close(); err != nil {
			t.Fatalf("close %q: %v", address, err)
		}
	}
}

// TestOpenRemoteBackendRejectsAnUnusableAddress keeps a bad saved address a
// startup error with the same sentence the settings form would show, instead of
// a client that fails on its first request.
func TestOpenRemoteBackendRejectsAnUnusableAddress(t *testing.T) {
	for _, address := range []string{
		"wss://relay.example:27656",
		"host.example:27655",
		"http://host.example:27655",
	} {
		if _, err := openRemoteBackend(address, "test-only-token-value-0000000000", ""); err == nil {
			t.Fatalf("%q was accepted", address)
		}
	}
}
