package main

import (
	"testing"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/desktop"
	"gcode/internal/host"
	"gcode/internal/pairinvite"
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
	if relay != "" {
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
	if err := tt.Click("Enable remote access"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Remote access on this device"); !ok {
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
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Remote access on this device"); ok {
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
			if !tt.HasText("Relay password (optional)") {
				t.Fatal("the configured relay has no optional password field")
			}
			if err := tt.Click("Allow other devices to connect"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			saved := saveSharingDialog(t, tt, store)
			if !saved.Enabled || saved.Relay != relay || saved.DirectAddress != "" {
				t.Fatalf("saved relay configuration: %+v", saved)
			}
		})
	}
}

func TestDesktopRemoteAccessUsesTheSelectedNetworkAddress(t *testing.T) {
	tt, store := sharingDialog(t, "light", "", 680)
	addresses := pairinvite.LANAddresses("27655")
	selected := "https://192.0.2.10:27655"
	if len(addresses) > 0 {
		for _, address := range addresses {
			if !tt.HasText(address) {
				t.Fatalf("missing available network address %q", address)
			}
		}
		selected = addresses[len(addresses)-1]
		dialog, _ := tt.AccessByRole(ui.RoleDialog, "Remote access on this device")
		button, ok := tt.Find(selected)
		if !ok {
			t.Fatalf("missing address button %q", selected)
		}
		tt.Scroll(dialog.Bounds.Center(), 0, max(0, button.Center().Y-dialog.Bounds.Center().Y))
		tt.Frame()
		if err := tt.Click(selected); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := tt.Click("Reachable HTTPS address"); err != nil {
			t.Fatal(err)
		}
		tt.Type(selected)
	}
	tt.Frame()
	saved := saveSharingDialog(t, tt, store)
	if saved.Enabled || saved.DirectAddress != selected || saved.Relay != "" {
		t.Fatalf("saved direct configuration: %+v", saved)
	}
}
