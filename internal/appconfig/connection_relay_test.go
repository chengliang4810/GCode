package appconfig

import (
	"context"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

// TestConfigureConnectionStoresARelayAddress pins the desktop entry shape: a
// relay address (wss://relay.example:27656#host-id) is a valid saved connection,
// and what is stored is the normalised string the settings screen shows.
func TestConfigureConnectionStoresARelayAddress(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager, err := OpenConnections(store)
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("test-only", 4)
	if err := manager.ConfigureConnection(context.Background(), contracts.ConnectionInput{
		URL: "  wss://gcode.yixi.top:27656#abc123/  ", Token: secret, Enabled: true,
	}); err != nil {
		t.Fatalf("relay address rejected: %v", err)
	}
	if got := manager.Credentials().URL; got != "wss://gcode.yixi.top:27656#abc123" {
		t.Fatalf("stored URL = %q, want the relay address without spaces or a trailing slash", got)
	}
}

// TestConfigureConnectionRefusesARelayAddressWithoutHostID keeps the one half a
// person can forget from producing a connection that can never work.
func TestConfigureConnectionRefusesARelayAddressWithoutHostID(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager, err := OpenConnections(store)
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("test-only", 4)
	if err := manager.ConfigureConnection(context.Background(), contracts.ConnectionInput{
		URL: "wss://gcode.yixi.top:27656", Token: secret, Enabled: true,
	}); err == nil {
		t.Fatal("a relay address without a host id was saved")
	}
}

// TestPairDevicePairsThroughTheRelay states the shape a new desktop pairs with:
// a relay address is dialed over the relay's unauthenticated pairing stream, so
// the failure a person sees when the relay is unreachable is the relay's, not
// an instruction to go find a direct address. The pairing code, not the
// address, decides who may pair.
func TestPairDevicePairsThroughTheRelay(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager, err := OpenConnections(store)
	if err != nil {
		t.Fatal(err)
	}
	_, err = manager.PairDevice(context.Background(), contracts.PairDeviceInput{
		Address: "ws://127.0.0.1:1#abc123", PairingCode: "abcd2345", DeviceName: "desk",
	})
	if err == nil {
		t.Fatal("pairing through an unreachable relay succeeded")
	}
	if got := err.Error(); strings.Contains(got, "direct connection") {
		t.Fatalf("a relay address was refused before dialing: %q", got)
	}
	if got := err.Error(); !strings.Contains(got, "relay") {
		t.Fatalf("the failure did not name the relay it dialed: %q", got)
	}
	if manager.Credentials().Token != "" {
		t.Fatal("a refused pairing saved a credential")
	}
}
