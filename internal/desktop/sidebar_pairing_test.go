package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/pairinvite"
)

func TestSidebarPairingCopiesTheDisplayedInvitation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := testApp(t, "default")
		if dark {
			a.state.Settings.Appearance.Mode = "dark"
			a.state.Settings.Appearance.ThemeID = "rcode-dark"
		}
		invite := pairinvite.Invitation{
			Name:      "Workstation",
			Link:      "gcode://connect?host=https%3A%2F%2Fworkstation.example&code=ABCDEFGH",
			ExpiresAt: time.Now().Add(time.Minute),
		}
		a.issuePairingInvitation = func() (pairinvite.Invitation, error) { return invite, nil }
		a.navigate("settings/Devices")
		tt := ui.NewTester(a.View, 900, 600)
		if err := tt.Click(a.t("Allow other devices to connect")); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for a.sidebarUI.pairing.bitmap == nil && time.Now().Before(deadline) {
			tt.Frame()
			time.Sleep(time.Millisecond)
		}
		if a.sidebarUI.pairing.bitmap == nil || !tt.HasText("Workstation") {
			t.Fatal("local pairing dialog did not show the device and QR")
		}
		if err := tt.Click(a.t("Copy pairing link")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := tt.Clipboard(); got != invite.Link {
			t.Fatal("clipboard did not receive the displayed invitation")
		}
	}
}
