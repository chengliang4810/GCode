package main

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/relaydial"
	"gcode/internal/storage"
)

func TestDesktopSharingStartsDirectTLSAndPreservesLocalIdentity(t *testing.T) {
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

	portReservation, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := portReservation.Addr().(*net.TCPAddr).Port
	address := strings.Replace(portReservation.Addr().String(), "127.0.0.1", "192.0.2.20", 1)
	portReservation.Close()
	input := contracts.LocalSharingInput{LocalSharing: contracts.LocalSharing{Enabled: true, DirectAddress: "https://" + address}}
	if err := sharing.Configure(input); err != nil {
		t.Fatal(err)
	}
	invite, err := sharing.Invite()
	if err != nil {
		t.Fatal(err)
	}
	link, ok := contracts.ParseConnectLink(invite.Link)
	if !ok || !strings.HasPrefix(link.Host, input.DirectAddress+"#sha256=") {
		t.Fatal("sharing did not generate a pinned HTTPS invitation")
	}
	target, err := contracts.ParseTarget(link.Host)
	if err != nil {
		t.Fatal(err)
	}
	// The advertised address is reserved for documentation; reach the same
	// listener on loopback and verify the actual certificate in the invite.
	target.Origin = "https://" + strings.Replace(address, "192.0.2.20", "127.0.0.1", 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pair, err := relaydial.Pair(ctx, target, link.Code, "Other desktop")
	if err != nil || pair.Device.Scope != hostauth.Admin {
		t.Fatalf("pair direct on port %d: %v", port, err)
	}
	client, err := relaydial.NewClient(target, pair.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	identity, err := client.Identity(ctx)
	if err != nil || identity.Name != invite.Name || identity.ID == "" || pair.HostID != identity.ID || pair.HostName != identity.Name {
		t.Fatalf("remote session reached wrong device: %v %+v", err, identity)
	}

	busy, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	conflicting := contracts.LocalSharingInput{LocalSharing: contracts.LocalSharing{Enabled: true, DirectAddress: "https://" + net.JoinHostPort("192.0.2.20", strconv.Itoa(busy.Addr().(*net.TCPAddr).Port))}}
	if err := sharing.Configure(conflicting); err == nil {
		t.Fatal("the occupied direct port was accepted")
	}
	if sharing.Settings() != input.LocalSharing {
		t.Fatal("failed apply replaced the current configuration")
	}
	again, err := sharing.Invite()
	if err != nil || again.Address != invite.Address {
		t.Fatalf("failed apply changed the sharing address or trust pin: %v", err)
	}

	grants, err := sharing.DeviceGrants()
	if err != nil || len(grants) != 1 || grants[0].ID != pair.Device.ID || grants[0].Terminal || grants[0].Screen {
		t.Fatalf("unexpected default grants %v %v", grants, err)
	}
	input.ScreenDevices = pair.Device.ID
	input.TerminalDevices = pair.Device.ID
	if err := sharing.Configure(input); err != nil {
		t.Fatal(err)
	}
	sharing.Close()
	reopened, err := openDesktopSharing(store, core, desktopHostRelayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	grants, err = reopened.DeviceGrants()
	if err != nil || len(grants) != 1 || !grants[0].Terminal || !grants[0].Screen {
		t.Fatalf("grant not restored %v %v", grants, err)
	}

	restored, err := reopened.Invite()
	if err != nil || restored.Address != invite.Address {
		t.Fatalf("reopening did not restore sharing: %v", err)
	}
	input.Revoke = []string{pair.Device.ID}
	input.TerminalDevices = ""
	input.ScreenDevices = ""
	if err := reopened.Configure(input); err != nil {
		t.Fatal(err)
	}
	if grants, err := reopened.DeviceGrants(); err != nil || len(grants) != 0 {
		t.Fatalf("revoke: %v %v", grants, err)
	}
	check, err := relaydial.NewClient(target, pair.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	if _, err := check.Snapshot(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("revoked access: %v", err)
	}
}
