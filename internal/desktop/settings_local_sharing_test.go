package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

type sharingFixture struct {
	settings contracts.LocalSharing
	saved    contracts.LocalSharingInput
}

func (s *sharingFixture) Settings() contracts.LocalSharing { return s.settings }
func (s *sharingFixture) Configure(input contracts.LocalSharingInput) error {
	s.saved = input
	return nil
}

func TestDesktopRemoteAccessSettingAppliesThroughLocalService(t *testing.T) {
	for _, dark := range []bool{false, true} {
		app := testApp(t, "default")
		if dark {
			app.state.Settings.Appearance.Mode = "dark"
			app.state.Settings.Appearance.ThemeID = "gcode-dark"
		}
		fixture := &sharingFixture{settings: contracts.LocalSharing{Relay: "wss://relay.example:27656"}}
		app.localSharing = fixture
		app.navigate("settings/Devices")
		tt := ui.NewTester(app.View, 900, 600)
		if err := tt.Click(app.t("Allow other devices to connect")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click(app.t("Configure remote access")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleDialog, app.t("Remote access on this device")); !ok {
			t.Fatal("the local device configuration did not open in a modal")
		}
		if !tt.HasText(app.t("Relay password (optional)")) {
			t.Fatal("the configured relay has no optional password field")
		}
		if err := tt.Click(app.t("Allow other devices to connect")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click(app.t("Save")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !fixture.saved.Enabled || fixture.saved.Relay != fixture.settings.Relay {
			t.Fatal("the form did not apply the selected relay through the local service")
		}
	}
}

func TestDesktopRemoteAccessUsesTheSelectedNetworkAddress(t *testing.T) {
	app := testApp(t, "default")
	fixture := &sharingFixture{}
	app.localSharing = fixture
	const lan = "https://192.0.2.10:27655"
	const vpn = "https://198.51.100.10:27655"
	app.sharingForm = sharingEditor{
		open:      true,
		input:     contracts.LocalSharingInput{LocalSharing: contracts.LocalSharing{Enabled: true, DirectAddress: lan}},
		addresses: []string{lan, vpn},
	}
	tt := ui.NewTester(app.View, 680, 600)
	if !tt.HasText(lan) || !tt.HasText(vpn) {
		t.Fatal("the form did not show both network addresses")
	}
	if err := tt.Click(vpn); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(app.t("Save")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !fixture.saved.Enabled || fixture.saved.DirectAddress != vpn || fixture.saved.Relay != "" {
		t.Fatalf("the form saved unexpected direct settings: %+v", fixture.saved.LocalSharing)
	}
}
