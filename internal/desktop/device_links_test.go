package desktop

import (
	"net/http/httptest"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/remote"
	"github.com/egoist/mygo/ui"
)

func TestDeviceLinkPreferenceBelongsToViewingComputer(t *testing.T) {
	for _, role := range []string{"admin", "control"} {
		t.Run(role, func(t *testing.T) {
			local, peer := desktopCore(t), desktopCore(t)
			if err := local.SetOpenLinksExternally(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			desktopExecute(t, peer, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir()}})
			before := desktopSnapshot(t, peer).Settings
			devices, err := remote.OpenDevices(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			issue := devices.IssueCode
			if role == "admin" {
				issue = devices.BootstrapCode
			}
			code, _, err := issue()
			if err != nil {
				t.Fatal(err)
			}
			_, token, err := devices.Pair(code, role)
			if err != nil {
				t.Fatal(err)
			}
			handler, err := (remote.Server{Core: peer, Devices: devices}).Handler()
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(handler)
			defer server.Close()
			client, err := remote.NewClient(server.URL, token)
			if err != nil {
				t.Fatal(err)
			}
			a, err := NewWithOptions(client, Options{DeviceLinks: local})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			var external string
			cfg := a.linkConfig("", "", func(raw string) { external = raw })
			const url = "https://example.org/guide"
			cfg.OpenLink(url)
			if cfg.Internal() || external != url {
				t.Fatalf("did not use local browser preference: %q", external)
			}
			cfg.SetInternal(true)
			if !cfg.Internal() || desktopSnapshot(t, local).Settings.General.OpenLinksExternally {
				t.Fatal("menu did not update local settings")
			}
			tt := ui.NewTester(func() { ui.Current().SetTheme(a.palette.UI()); a.webLinkPreferenceSwitch() }, 410, 90)
			if err := tt.Click("Toggle Open web links in the default browser"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if cfg.Internal() || !desktopSnapshot(t, local).Settings.General.OpenLinksExternally {
				t.Fatal("preference switch missed local settings")
			}
			after := desktopSnapshot(t, peer).Settings
			if after.Revision != before.Revision || after.General.OpenLinksExternally != before.General.OpenLinksExternally {
				t.Fatal("client link preference mutated remote settings")
			}
		})
	}
}
