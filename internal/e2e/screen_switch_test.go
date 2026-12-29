//go:build e2e && windows

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostrelay"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

func TestDesktopScreenSwitch(t *testing.T) {
	binary, artifacts := testPaths(t)
	data := t.TempDir()
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	config := store.ConfigDirectory()
	devices, err := remote.OpenDevices(config)
	if err != nil {
		t.Fatal(err)
	}
	pair := func(name string) (remote.Device, string) {
		t.Helper()
		code, _, err := devices.RefreshLocalPairingCode()
		if err != nil {
			t.Fatal(err)
		}
		device, token, err := devices.Pair(code, name)
		if err != nil {
			t.Fatal(err)
		}
		return device, token
	}
	phone, token := pair("小林的手机")
	tablet, otherToken := pair("研发办公室 · Samsung Galaxy Tab S10 Ultra")
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin := "https://" + socket.Addr().String()
	public := strings.Replace(origin, "127.0.0.1", "192.0.2.20", 1)
	_, cert, err := hostrelay.TLSConfig("", "", true, config, socket.Addr())
	socket.Close()
	if err != nil {
		t.Fatal(err)
	}
	target, err := contracts.ParseTarget(public + "#sha256=" + cert.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	target.Origin = origin
	if err = store.Save("local-sharing.json", contracts.LocalSharing{DirectAddress: public}); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}

	app := startApp(t, binary, artifacts, "devices-light", data, "--local", "--language", "zh-CN", "--appearance", "light", "--width", "1160", "--height", "780")
	screen, terminal := "screen-grant-"+phone.ID, "terminal-grant-"+phone.ID
	absent := func(keys ...string) {
		t.Helper()
		app.await("controls removed", func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			for _, key := range keys {
				if _, err := tree.findKey(key); err == nil {
					return fmt.Errorf("%s still present", key)
				}
			}
			return nil
		})
	}
	checkSaved := func(screen, terminal string) {
		t.Helper()
		app.await("per-device permissions persisted", func() error {
			b, err := os.ReadFile(filepath.Join(config, "local-sharing.json"))
			if err != nil {
				return err
			}
			var saved struct{ TerminalDevices, ScreenDevices, DirectAddress string }
			if err = json.Unmarshal(b, &saved); err != nil {
				return err
			}
			if saved.TerminalDevices != terminal || saved.ScreenDevices != screen || saved.DirectAddress != public {
				return fmt.Errorf("unexpected device settings: %+v", saved)
			}
			return nil
		})
	}
	status := func(id, label string) {
		t.Helper()
		app.await("device "+id+" "+label, func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			node, err := tree.findKey("device-status-" + id)
			if err != nil {
				return err
			}
			if node.Label != label {
				return fmt.Errorf("status is %q", node.Label)
			}
			return nil
		})
	}

	app.act("sidebar-devices", "press", "")
	app.waitChecked("pairing-switch", false)
	status(phone.ID, "离线")
	status(tablet.ID, "离线")
	app.waitChecked(screen, false)
	app.waitChecked(terminal, false)
	app.act(screen, "press", "")
	checkSaved(phone.ID, "")
	app.act(terminal, "press", "")
	checkSaved(phone.ID, phone.ID)
	app.waitChecked(screen, true)
	app.waitChecked(terminal, true)
	app.waitChecked("screen-grant-"+tablet.ID, false)
	app.waitChecked("terminal-grant-"+tablet.ID, false)
	app.captureAfterIdle("offline")
	app.act("pairing-configure-sharing", "press", "")
	app.waitKey("local-sharing-direct-address")
	absent(screen, terminal, "remove-device-"+phone.ID)
	app.captureAfterIdle("advanced")
	app.act("local-sharing-save", "press", "")
	app.waitChecked(screen, true)
	app.waitChecked(terminal, true)
	app.act("pairing-switch", "press", "")
	app.waitKey("pairing-show-code")
	absent("pairing-qr")
	app.act("pairing-show-code", "press", "")
	app.waitKey("pairing-qr")
	app.act("pairing-hide-code", "press", "")
	app.waitKey("pairing-show-code")
	absent("pairing-qr", "copy-pairing-link")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	connect := func(secret string) (*remote.Client, <-chan contracts.Event) {
		t.Helper()
		client, err := relaydial.NewClient(target, secret)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { client.Close() })
		events, err := client.Subscribe(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return client, events
	}
	client, events := connect(token)
	status(phone.ID, "在线")
	status(tablet.ID, "离线")
	app.captureAfterIdle("devices")
	other, otherEvents := connect(otherToken)
	status(tablet.ID, "在线")
	app.act("remove-device-"+phone.ID, "press", "")
	app.waitKey("remove-paired-device-confirm")
	app.captureAfterIdle("confirm")
	app.act("remove-paired-device-cancel", "press", "")
	status(phone.ID, "在线")
	if _, err := client.Snapshot(ctx); err != nil {
		t.Fatalf("cancel affected connection: %v", err)
	}
	app.act("remove-device-"+phone.ID, "press", "")
	app.act("remove-paired-device-confirm", "press", "")
	absent(screen, terminal, "remove-device-"+phone.ID)
	checkSaved("", "")
	app.await("removed client disconnected", func() error {
		select {
		case e, ok := <-events:
			if !ok || e.Kind == contracts.EventConnectionDisconnected {
				return nil
			}
		default:
		}
		return fmt.Errorf("waiting for disconnect")
	})
	if _, err := client.Snapshot(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("old credential still accepted: %v", err)
	}
	client.Close()
	if _, err := other.Snapshot(ctx); err != nil {
		t.Fatalf("unrelated device lost access: %v", err)
	}
	status(tablet.ID, "在线")
	for len(otherEvents) > 0 {
		if e := <-otherEvents; e.Kind == contracts.EventConnectionDisconnected {
			t.Fatal("unrelated connection restarted")
		}
	}
	other.Close()
	status(tablet.ID, "离线")
	app.act("dialog-close", "press", "")
	app.act("sidebar-settings", "press", "")
	app.act("settings-nav-Devices", "press", "")
	key := "settings-local-screen-grant-" + tablet.ID
	app.waitChecked(key, false)
	app.act(key, "press", "")
	checkSaved(tablet.ID, "")
	app.captureAfterIdle("settings")
	app.stop()

	app = startApp(t, binary, artifacts, "devices-dark", data, "--local", "--language", "zh-CN", "--appearance", "dark", "--width", "900", "--height", "600")
	app.act("sidebar-devices", "press", "")
	app.waitChecked("pairing-switch", true)
	app.waitChecked("screen-grant-"+tablet.ID, true)
	app.waitChecked("terminal-grant-"+tablet.ID, false)
	absent(screen, terminal, "remove-device-"+phone.ID)
	app.captureAfterIdle("narrow")
	app.act("screen-grant-"+tablet.ID, "press", "")
	checkSaved("", "")
	app.act("remove-device-"+tablet.ID, "press", "")
	app.act("remove-paired-device-confirm", "press", "")
	absent("screen-grant-"+tablet.ID, "remove-device-"+tablet.ID)
	app.waitKey("paired-devices-empty")
	app.captureAfterIdle("empty")
	app.stop()
}
