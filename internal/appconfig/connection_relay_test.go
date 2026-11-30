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

// TestPairDeviceRefusesARelayAddress states why a new desktop cannot pair
// through the relay: the relay authenticates a client with an already-paired
// device token, and pairing is what creates that token. The refusal has to name
// the fix instead of failing as a network error.
func TestPairDeviceRefusesARelayAddress(t *testing.T) {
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
		Address: "wss://gcode.yixi.top:27656#abc123", PairingCode: "abcd2345", DeviceName: "desk",
	})
	if err == nil {
		t.Fatal("pairing through the relay succeeded")
	}
	if got := err.Error(); !strings.Contains(got, "direct connection") {
		t.Fatalf("the refusal did not name the direct connection: %q", got)
	}
	if manager.Credentials().Token != "" {
		t.Fatal("a refused pairing saved a credential")
	}
}
