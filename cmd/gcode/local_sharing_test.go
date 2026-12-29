package main

import (
	"context"
	"errors"
	"net"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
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
	if err := sharing.SetScreenEnabled("unknown", true); err == nil {
		t.Fatal("accepted an unpaired device")
	}
	if err := sharing.SetScreenEnabled(pair.Device.ID, true); err != nil {
		t.Fatal(err)
	}
	if sharing.config.TerminalDevices != "" || !sharing.screen.isAllowed(pair.Device.ID) {
		t.Fatal("screen switch affected another permission or did not apply live")
	}
	if runtime.GOOS == "windows" {
		open := func() string {
			t.Helper()
			token, err := client.Screen(ctx, remote.ScreenAction{Action: "open"})
			if err != nil || len(token) == 0 {
				t.Fatalf("open: %v", err)
			}
			return string(token)
		}
		closeSession := func(token string) error {
			_, err := client.Screen(ctx, remote.ScreenAction{Action: "close", Session: token})
			return err
		}
		if err := closeSession(open()); err != nil {
			t.Fatal(err)
		}
		old := open()
		if err := sharing.SetScreenEnabled(pair.Device.ID, false); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Screen(ctx, remote.ScreenAction{Action: "open"}); !errors.Is(err, remote.ErrScreenDisabled) {
			t.Fatalf("disabled device did not receive the permission error: %v", err)
		}
		if err := sharing.SetScreenEnabled(pair.Device.ID, true); err != nil {
			t.Fatal(err)
		}
		if err := closeSession(old); !errors.Is(err, remote.ErrScreenEnded) {
			t.Fatalf("revoked session did not return the end-of-session error: %v", err)
		}
		if err := closeSession(open()); err != nil {
			t.Fatal(err)
		}
	}
	input.LocalSharing = sharing.Settings()
	if err := sharing.SetTerminalEnabled(pair.Device.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := sharing.Configure(input); err != nil {
		t.Fatal(err)
	}
	sharing.Close()
	cli, err := openDesktopSharing(store, core, desktopHostRelayOptions{url: "ws://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if cli.screen == nil || !cli.screen.isAllowed(pair.Device.ID) {
		t.Fatal("command-line relay dropped the saved screen grant")
	}
	for _, enabled := range []bool{false, true} {
		if err := cli.SetScreenEnabled(pair.Device.ID, enabled); err != nil {
			t.Fatal(err)
		}
	}
	cli.Close()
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
	if err := reopened.RemoveDevice(pair.Device.ID); err != nil {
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
	pending, ok := contracts.ParseConnectLink(restored.Link)
	if !ok {
		t.Fatal("invalid pending invitation")
	}
	if _, err := relaydial.Pair(ctx, target, pending.Code, pair.Device.Name); err == nil || ctx.Err() != nil {
		t.Fatalf("invitation issued before removal survived: %v", err)
	}
	invitation, err := reopened.Invite()
	if err != nil {
		t.Fatal(err)
	}
	fresh, ok := contracts.ParseConnectLink(invitation.Link)
	if !ok {
		t.Fatal("invalid new invitation")
	}
	againPaired, err := relaydial.Pair(ctx, target, fresh.Code, pair.Device.Name)
	if err != nil || againPaired.Device.ID == pair.Device.ID || againPaired.Token == pair.Token {
		t.Fatalf("expected a new identity after pairing again: %v", err)
	}
	grants, err = reopened.DeviceGrants()
	if err != nil || len(grants) != 1 || grants[0].Screen || grants[0].Terminal || grants[0].Online {
		t.Fatalf("new pairing inherited permissions or connection state: %+v, %v", grants, err)
	}
	if err := reopened.SetTerminalEnabled(pair.Device.ID, true); err == nil {
		t.Fatal("stale permission change reauthorized a deleted device")
	}
}
