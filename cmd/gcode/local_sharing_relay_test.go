package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/relay"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

func TestDesktopSharingRemovesOnlySelectedRelayDevice(t *testing.T) {
	router, err := relay.NewServer(relay.Options{Limits: relay.DefaultLimits()})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := router.Handler()
	if err != nil {
		t.Fatal(err)
	}
	endpoint := httptest.NewServer(handler)
	defer endpoint.Close()
	defer router.Hub().Close()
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
	sharing, err := openDesktopSharing(store, core, desktopHostRelayOptions{url: "ws" + strings.TrimPrefix(endpoint.URL, "http")})
	if err != nil {
		t.Fatal(err)
	}
	defer sharing.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	pair := func() (*remote.Client, string) {
		t.Helper()
		invite, err := sharing.Invite()
		if err != nil {
			t.Fatal(err)
		}
		link, ok := contracts.ParseConnectLink(invite.Link)
		if !ok {
			t.Fatal("invalid relay invitation")
		}
		target, err := contracts.ParseTarget(link.Host)
		if err != nil || !target.Relay || strings.Contains(link.Host, "@lan=") {
			t.Fatalf("expected a relay-only invitation: %v", err)
		}
		binding, err := relaydial.Pair(ctx, target, link.Code, "Phone")
		if err != nil {
			t.Fatal(err)
		}
		client, err := relaydial.NewClient(target, binding.Token)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { client.Close() })
		return client, binding.Device.ID
	}
	first, firstID := pair()
	second, secondID := pair()
	events, err := first.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	otherEvents, err := second.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{firstID, secondID} {
		if err := sharing.SetScreenEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS == "windows" {
		if _, err := first.Screen(ctx, remote.ScreenAction{Action: "open"}); err != nil {
			t.Fatal(err)
		}
		if _, err := second.Screen(ctx, remote.ScreenAction{Action: "open"}); !errors.Is(err, remote.ErrScreenBusy) {
			t.Fatalf("second viewer did not receive a busy error: %v", err)
		}
	}
	if err := sharing.SetTerminalEnabled(secondID, true); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Name: "Remote", Path: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(ctx)
	if err != nil || len(snapshot.Projects) == 0 {
		t.Fatalf("project snapshot: %v", err)
	}
	create := contracts.CreateTerminal{ProjectID: snapshot.Projects[0].ID}
	if err := first.CreateTerminal(ctx, create); err == nil {
		t.Fatal("terminal access leaked to another device")
	}
	if err := second.CreateTerminal(ctx, create); err != nil {
		t.Fatalf("enabling terminal access did not take effect: %v", err)
	}
	waitForTerminals := func(count int) {
		t.Helper()
		deadline := time.NewTimer(4 * time.Second)
		defer deadline.Stop()
		for len(second.LocalSnapshot().Terminals) != count {
			select {
			case event, ok := <-otherEvents:
				if !ok || event.Kind == contracts.EventConnectionDisconnected {
					t.Fatal("terminal grant change interrupted the connection")
				}
			case <-deadline.C:
				t.Fatalf("live device sees %d terminals, want %d", len(second.LocalSnapshot().Terminals), count)
			}
		}
	}
	waitForTerminals(1)
	if err := sharing.SetTerminalEnabled(secondID, false); err != nil {
		t.Fatal(err)
	}
	waitForTerminals(0)
	if err := second.CreateTerminal(ctx, create); err == nil {
		t.Fatal("disabled device could still create a terminal")
	}
	if err := sharing.SetTerminalEnabled(secondID, true); err != nil {
		t.Fatal(err)
	}
	waitForTerminals(1)
	if err := sharing.SetTerminalEnabled(secondID, false); err != nil {
		t.Fatal(err)
	}
	waitForTerminals(0)
	if err := sharing.RemoveDevice(firstID); err != nil {
		t.Fatal(err)
	}
	wait := time.NewTimer(4 * time.Second)
	defer wait.Stop()
waitDisconnect:
	for {
		select {
		case e, ok := <-events:
			if !ok || e.Kind == contracts.EventConnectionDisconnected {
				break waitDisconnect
			}
		case <-wait.C:
			t.Fatal("removed relay stream stayed open")
		}
	}
	if err := first.CheckHealth(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("removed credential was accepted: %v", err)
	}
	if err := second.CheckHealth(ctx); err != nil {
		t.Fatalf("the other device lost access: %v", err)
	}
	if runtime.GOOS == "windows" {
		if _, err := second.Screen(ctx, remote.ScreenAction{Action: "open"}); err != nil {
			t.Fatalf("revoked viewer still owns the screen: %v", err)
		}
	}
	for len(otherEvents) > 0 {
		if e := <-otherEvents; e.Kind == contracts.EventConnectionDisconnected {
			t.Fatal("other relay stream was interrupted")
		}
	}
	grants, err := sharing.DeviceGrants()
	if err != nil || len(grants) != 1 || grants[0].ID != secondID || !grants[0].Online || !grants[0].Screen || grants[0].Terminal {
		t.Fatalf("remaining device: %+v, %v", grants, err)
	}
}
