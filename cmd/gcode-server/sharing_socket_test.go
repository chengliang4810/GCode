package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/pairinvite"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

func TestConfiguredFreshProfileCanStartServer(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "profile")
	config := sharingConfig{DirectAddress: "https://192.0.2.20:27655", Listen: ":27655"}
	if err := saveSharingConfig(directory, config); err != nil {
		t.Fatal(err)
	}
	saved, err := loadSharingConfig(directory)
	if err != nil || saved != config {
		t.Fatalf("read saved sharing config: %v, match=%t", err, saved == config)
	}
	store, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRunningServiceIssuesFreshInvitationsOverPrivateSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("local pairing socket requires Unix filesystem permissions")
	}
	directory, err := os.MkdirTemp("", "gc")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(directory)
	devices, err := remote.OpenDevices(directory)
	if err != nil {
		t.Fatal(err)
	}
	issue := func() (pairinvite.Invitation, error) {
		return pairinvite.Issue(devices, "Test device", "https://192.168.1.20:27655")
	}
	stop, err := startPairingSocket(directory, issue)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	read := func() contracts.ConnectLink {
		t.Helper()
		conn, err := net.DialTimeout("unix", pairingSocket(directory), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		var reply invitationReply
		if err := json.NewDecoder(conn).Decode(&reply); err != nil || reply.Error != "" {
			t.Fatalf("local invitation failed: %v %s", err, reply.Error)
		}
		link, ok := contracts.ParseConnectLink(reply.Invitation.Link)
		if !ok {
			t.Fatal("received an invalid invitation link")
		}

		return link
	}
	first := read()
	second := read()
	if _, _, err := devices.Pair(first.Code, "Expired invitation"); err == nil {
		t.Fatal("the previously displayed invitation was not invalidated")
	}
	if device, _, err := devices.Pair(second.Code, "Phone"); err != nil || device.Scope != hostauth.Admin {
		t.Fatalf("first pairing: %v, scope=%s", err, device.Scope)
	}
	next := read()
	if device, _, err := devices.Pair(next.Code, "Desktop"); err != nil || device.Scope != hostauth.Control {
		t.Fatalf("second pairing: %v, scope=%s", err, device.Scope)
	}
}

func TestTerminalInvitationPrintsQRAndIdenticalLink(t *testing.T) {
	invite := pairinvite.Invitation{
		Link:      "gcode://connect?host=https%3A%2F%2F192.168.1.20&code=ABCDEFGH",
		ExpiresAt: time.Now().Add(time.Minute),
	}
	var output strings.Builder
	if err := emitInvitation(&output, invite, false); err != nil || !strings.Contains(output.String(), invite.Link) || !strings.Contains(output.String(), "▀") {
		t.Fatal("terminal output does not contain the QR and its link")
	}
	output.Reset()
	if err := emitInvitation(&output, invite, true); err != nil || output.String() != invite.Link+"\n" {
		t.Fatal("link-only output contains unexpected data")
	}
}

func TestRelayConfigurationRejectsExtraRoutesBeforeStartup(t *testing.T) {
	const relay = "wss://127.0.0.1:1"
	for _, listen := range []string{defaultListen, "[::1]:0"} {
		if got, err := relayConfiguration(relay, "", listen); err != nil || got != relay {
			t.Errorf("listen %s: %q %v", listen, got, err)
		}
	}
	for _, listen := range []string{"", ":0", "0.0.0.0:0", "[::]:0", "192.168.1.10:27655", "example.invalid:1234"} {
		if _, err := relayConfiguration(relay, "", listen); err == nil {
			t.Errorf("accepted %q", listen)
		}
	}
	for _, tc := range []struct {
		name    string
		saved   sharingConfig
		args    []string
		message string
	}{
		{"flags", sharingConfig{}, []string{"--relay", relay, "--listen", ":0", "--allow-insecure-listen"}, "loopback"},
		{"saved listen", sharingConfig{Listen: ":0"}, []string{"--relay", relay}, "loopback"},
		{"saved advertise", sharingConfig{DirectAddress: "https://10.0.0.1:443"}, []string{"--relay", relay}, "either"},
		{"saved relay", sharingConfig{Relay: relay}, []string{"--advertise", "https://10.0.0.1:443"}, "either"},
		{"password", sharingConfig{}, []string{"--relay-password-file", "unused"}, "requires --relay"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := saveSharingConfig(dir, tc.saved); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"--data-dir", dir, "--tls-cert", "unused.pem"}, tc.args...)
			_, _, err := runCLI(t, false, args...)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("run = %v", err)
			}
		})
	}
}
