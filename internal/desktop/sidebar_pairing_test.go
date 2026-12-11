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
			a.state.Settings.Appearance.ThemeID = "gcode-dark"
		}
		invite := pairinvite.Invitation{
			Name:      "Workstation",
			Link:      "gcode://connect?host=https%3A%2F%2Fworkstation.example&code=ABCDEFGH",
			ExpiresAt: time.Now().Add(time.Minute),
		}
		a.issuePairingInvitation = func() (pairinvite.Invitation, error) { return invite, nil }
		tt := ui.NewTester(a.View, 900, 600)
		if err := tt.Click(a.t("Devices")); err != nil {
			t.Fatal(err)
		}
		checkInvitation := func() {
			t.Helper()
			if _, ok := tt.Find(a.t("Pairing QR code")); !ok || !tt.HasText(invite.Name) {
				t.Fatal("local pairing dialog did not show the device and QR")
			}
			if err := tt.Click(a.t("Copy pairing link")); err != nil {
				t.Fatal(err)
			}
			if got := tt.Clipboard(); got != invite.Link {
				t.Fatal("clipboard did not receive the displayed invitation")
			}
		}
		checkInvitation()
		invite.Name = "Refreshed workstation"
		invite.Link = "gcode://connect?host=https%3A%2F%2Fworkstation.example&code=JKLMNPQR"
		if err := tt.Click(a.t("Refresh pairing invitation")); err != nil {
			t.Fatal(err)
		}
		checkInvitation()
		if tt.HasExactText("Workstation") {
			t.Fatal("refresh retained the previous invitation")
		}
	}
}
