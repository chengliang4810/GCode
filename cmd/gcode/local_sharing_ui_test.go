package main

import (
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/desktop"
	"gcode/internal/host"
	"gcode/internal/pairinvite"
	"gcode/internal/remote"
	"gcode/internal/storage"
	"github.com/egoist/mygo/ui"
)

func sharingDialog(t *testing.T, mode, relay string, width float32) (*ui.Tester, *storage.Store) {
	t.Helper()
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings := snapshot.Settings
	settings.General.Language = "en"
	settings.Appearance.Mode = mode
	settings.Appearance.ThemeID = "gcode-" + mode
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	sharing, err := openDesktopSharing(store, core, desktopHostRelayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sharing.Close)
	if relay == "" {
		if saved := sharing.Settings(); saved.Relay != "wss://relay.yixi.top" || saved.DirectAddress != "" || saved.Enabled {
			t.Fatalf("defaults: %+v", saved)
		}
	} else {
		err := sharing.Configure(contracts.LocalSharingInput{LocalSharing: contracts.LocalSharing{Relay: relay}})
		if err != nil {
			t.Fatal(err)
		}
	}
	app, err := desktop.NewWithOptions(core, desktop.Options{KeepServiceOpen: true, LocalSharing: sharing, IssuePairingInvitation: sharing.Invite})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.OpenRoute("settings/Devices")
	tt := ui.NewTester(app.View, width, 600)
	if err := tt.Click("Advanced settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Advanced settings"); !ok {
		t.Fatal("the local device configuration did not open in a modal")
	}
	return tt, store
}

func saveSharingDialog(t *testing.T, tt *ui.Tester, store *storage.Store) contracts.LocalSharing {
	t.Helper()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Advanced settings"); ok {
		t.Fatalf("saving local sharing settings failed: %v", tt.Texts())
	}
	var saved desktopSharingFile
	if err := store.Load("local-sharing.json", &saved); err != nil {
		t.Fatal(err)
	}
	return saved.LocalSharing
}

func TestDesktopRemoteAccessSettingAppliesThroughLocalService(t *testing.T) {
	const relay = "wss://127.0.0.1:1"
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			tt, store := sharingDialog(t, mode, relay, 900)
			if _, ok := tt.Find("Relay password (optional)"); !ok {
				t.Fatal("missing password field")
			}
			if _, ok := tt.Find("Reachable HTTPS address"); ok {
				t.Fatal("direct address offered for a relay")
			}
			if err := tt.Click("Relay password (optional)"); err != nil {
				t.Fatal(err)
			}
			tt.Type("test")
			tt.Frame()
			saved := saveSharingDialog(t, tt, store)
			if saved.Enabled || saved.Relay != relay || saved.DirectAddress != "" {
				t.Fatalf("saved relay configuration: %+v", saved)
			}
		})
	}
}

func TestDesktopRemoteAccessDefaultsToRelayOnly(t *testing.T) {
	tt, _ := sharingDialog(t, "light", "", 680)
	for _, address := range pairinvite.LANAddresses(pairinvite.DefaultPort) {
		if tt.HasText(address) {
			t.Fatalf("unexpected IP picker %q", address)
		}
	}
	if _, ok := tt.Find("Relay password (optional)"); !ok {
		t.Fatalf("default relay absent: %v", tt.Texts())
	}
}

func TestDesktopSharingSwitchesAddressWithoutSavingHiddenField(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			const relay = "wss://127.0.0.1:1"
			tt, store := sharingDialog(t, mode, relay, 680)
			if err := tt.Click("Relay address"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(0, ui.KeyBackspace)
			tt.Frame()
			if _, ok := tt.Find("Relay password (optional)"); ok {
				t.Fatal("password visible in direct mode")
			}
			if err := tt.Click("Reachable HTTPS address"); err != nil {
				t.Fatal(err)
			}
			tt.Type("https://10.0.0.2:27655")
			tt.Frame()
			if err := tt.Click("Relay address"); err != nil {
				t.Fatal(err)
			}
			tt.Type(relay)
			tt.Frame()
			if _, ok := tt.Find("Reachable HTTPS address"); ok {
				t.Fatal("direct address visible in relay mode")
			}
			saved := saveSharingDialog(t, tt, store)
			if saved.Relay != relay || saved.DirectAddress != "" {
				t.Fatalf("saved stale address: %+v", saved)
			}
		})
	}
}

func TestDesktopPairedDeviceSwitchRestoresAfterWriteFailure(t *testing.T) {
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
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
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings := snapshot.Settings
	settings.General.Language = "en"
	settings.Appearance.FontSize = 20
	settings.Appearance.ReduceMotion = true
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(store.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	device, token, err := devices.Pair(code, "Research and development office · Galaxy tablet")
	if err != nil {
		t.Fatal(err)
	}
	sharing, err := openDesktopSharing(store, core, desktopHostRelayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer sharing.Close()
	app, err := desktop.NewWithOptions(core, desktop.Options{KeepServiceOpen: true, LocalSharing: sharing, IssuePairingInvitation: sharing.Invite})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	app.OpenRoute("settings/Devices")
	tt := ui.NewTester(app.View, 900, 600)
	label := "Terminal " + device.Name
	check := func(enabled bool) ui.Rect {
		t.Helper()
		node, ok := tt.AccessByRole(ui.RoleSwitch, label)
		if !ok || node.Disabled || node.Checked != enabled || node.Offscreen {
			t.Fatalf("terminal switch, want %t, found %v: %+v", enabled, ok, node)
		}
		b := node.Bounds
		if b.W <= 0 || b.X < 0 || b.X+b.W > 900 || b.Y < 0 || b.Y+b.H > 600 {
			t.Fatalf("terminal switch clipped: %+v", b)
		}
		grants, err := sharing.DeviceGrants()
		if err != nil || len(grants) != 1 || grants[0].Terminal != enabled || grants[0].Screen {
			t.Fatalf("unexpected grants: %+v, %v", grants, err)
		}
		return b
	}
	before := check(false)
	remove, ok := tt.Find("Delete device " + device.Name)
	if !ok || remove.X+remove.W > 900 || remove.Y+remove.H > 600 {
		t.Fatalf("remove control is not reachable: %+v", remove)
	}
	t.Logf("900x600, font 20: terminal=%+v delete=%+v", before, remove)
	// An empty directory makes the isolated settings file unwritable on all platforms.
	blocked := filepath.Join(store.ConfigDirectory(), "local-sharing.json")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if after := check(false); before != after {
		t.Fatalf("write failure moved the switch: %+v -> %+v", before, after)
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if err := tt.Focus(label); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	check(true)

	table := filepath.Join(store.ConfigDirectory(), "devices.json")
	if err := os.Rename(table, table+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(table, 0700); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Delete device " + device.Name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Confirm delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Could not save the removal.") {
		t.Fatalf("failed removal was not actionable: %v", tt.Texts())
	}
	if _, err := sharing.host.Devices.Authorize(token); err == nil {
		t.Fatal("credential remained active after a failed write")
	}
	network := contracts.LocalSharingInput{LocalSharing: contracts.LocalSharing{Relay: "wss://127.0.0.1:1"}}
	if err := sharing.Configure(network); err == nil {
		t.Fatal("reloaded a device table with unsaved revocations")
	}
	if err := os.Remove(table); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(table+".saved", table); err != nil {
		t.Fatal(err)
	}
	if err := sharing.Configure(network); err != nil {
		t.Fatal(err)
	}
	if _, err := sharing.host.Devices.Authorize(token); err == nil {
		t.Fatal("changing network settings restored a removed device")
	}
	if err := tt.Click("Confirm delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, open := tt.AccessByRole(ui.RoleDialog, "Delete device"); open || !tt.HasText("No paired devices") {
		t.Fatal("retry failed to complete removal")
	}
	reloaded, err := remote.OpenDevices(store.ConfigDirectory())
	if err != nil || !reloaded.Empty() {
		t.Fatalf("device was not removed from disk: %v", err)
	}
	var saved desktopSharingFile
	if err := store.Load("local-sharing.json", &saved); err != nil || saved.TerminalDevices != "" {
		t.Fatalf("stale terminal grant after removal: %v", err)
	}
}
