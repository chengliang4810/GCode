package main

import (
	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/storage"
	"testing"
)

func TestDesktopRelayNeedsOnlyAnAddress(t *testing.T) {
	options := desktopHostRelayOptions{url: "wss://relay.example"}
	if err := options.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopRelayNeverSelectsAutomaticListenerOrFallback(t *testing.T) {
	const relay = "wss://127.0.0.1:1"
	const direct = "https://10.0.0.2:27655"
	for _, tc := range []struct {
		relay, direct  string
		auto, rejected bool
	}{
		{"", "", true, false},
		{"", direct, false, false},
		{relay, "", false, false},
		{relay, direct, false, true},
	} {
		options := sharingOptions(desktopSharingFile{LocalSharing: contracts.LocalSharing{Enabled: true, Relay: tc.relay, DirectAddress: tc.direct}})
		if options.autoLAN() != tc.auto || (options.validate() != nil) != tc.rejected {
			t.Fatalf("wrong mode: %+v", tc)
		}
	}
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	sharing, err := openDesktopSharing(store, core, desktopHostRelayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer sharing.Close()
	valid := contracts.LocalSharingInput{LocalSharing: contracts.LocalSharing{Enabled: true, Relay: relay}}
	if err := sharing.Configure(valid); err != nil {
		t.Fatal(err)
	}
	if invite, err := sharing.Invite(); err == nil || invite.Link != "" {
		t.Fatal("unreachable relay produced an invitation")
	}
	conflict := valid
	conflict.DirectAddress = direct
	if err := sharing.Configure(conflict); err == nil || sharing.Settings() != valid.LocalSharing {
		t.Fatal("mixing relay and direct did not preserve the active configuration")
	}
	var saved desktopSharingFile
	if err := store.Load("local-sharing.json", &saved); err != nil || saved.LocalSharing != valid.LocalSharing {
		t.Fatalf("stored invalid route: %v", err)
	}
	sharing.Close()
	saved.DirectAddress = direct
	if err := store.Save("local-sharing.json", saved); err != nil {
		t.Fatal(err)
	}
	reopened, err := openDesktopSharing(store, core, desktopHostRelayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.failure == nil || reopened.stop != nil || reopened.issue != nil {
		t.Fatal("stored conflict started remote access")
	}
}
