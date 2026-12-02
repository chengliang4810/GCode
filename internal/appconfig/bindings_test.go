package appconfig

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func TestDesktopBindingsKeepIndependentTokensAndShareRelayPassword(t *testing.T) {
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager, err := OpenConnections(store)
	if err != nil {
		t.Fatal(err)
	}
	first := "wss://relay.example#first"
	second := "wss://relay.example#second"
	firstToken, secondToken := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for _, input := range []contracts.ConnectionInput{
		{URL: "wss://Relay.Example:443/#first", Enabled: true, Token: firstToken, RelayPassword: "secret"},
		{URL: second, Enabled: true, Token: secondToken},
	} {
		if err := manager.ConfigureConnection(t.Context(), input); err != nil {
			t.Fatal(err)
		}
	}
	if err := manager.SelectDevice(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenConnections(store)
	if err != nil {
		t.Fatal(err)
	}
	if value := reopened.Credentials(); value.URL != first || value.Token != firstToken || value.RelayPassword != "secret" {
		t.Fatal("restoring selection lost its independent token or relay password")
	}
	value, ok := reopened.CredentialsFor(second)
	if !ok || value.Token != secondToken || value.RelayPassword != "secret" {
		t.Fatal("second device lost its independent token or shared password")
	}
	if err := reopened.SelectDevice(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	info, err := reopened.ConnectionInfo(t.Context())
	if err != nil || info.Enabled || len(info.Devices) != 2 {
		t.Fatalf("switching to this device lost saved bindings: %+v %v", info, err)
	}
}
