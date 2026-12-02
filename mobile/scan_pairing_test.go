package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/mobileqrscan"
)

func TestScanPairingInvitationWaitsForConfirmation(t *testing.T) {
	app := newApp()
	app.startPairing()
	app.scanPairingCode = func(context.Context, mobileqrscan.Labels) (string, error) {
		return "gcode://connect?host=wss%3A%2F%2Frelay.example%23pc&name=Workstation&code=ABCDEFGH", nil
	}
	tester := ui.NewTester(func(c *ui.Context) { app.connectionCard(c, app.phoneTokens(c)) }, 360, 760)
	tester.Frame()
	button := buttonBox(t, tester, app.t("Scan pairing QR code"))
	tester.ClickAt(button.X+button.W/2, button.Y+button.H/2)
	tester.Frame()
	if app.host != "wss://relay.example#pc" || app.code != "ABCDEFGH" || !tester.HasText("Workstation") {
		t.Fatal("scan did not populate the pairing confirmation view")
	}
	if app.busy || app.link.connected() {
		t.Fatal("scan attempted to pair without confirmation")
	}
}

func TestPairingScannerDenialAndCancel(t *testing.T) {
	for _, err := range []error{nil, mobileqrscan.ErrPermission} {
		app := newApp()
		app.startPairing()
		app.host = "https://device.example"
		app.scanPairingCode = func(context.Context, mobileqrscan.Labels) (string, error) {
			return "", err
		}
		app.scanInvitation()
		if app.scanningPairingCode || app.host != "https://device.example" {
			t.Fatal("scanner cancel or denial changed the existing draft")
		}
		if (app.phone.pairingNotice != "") != (err != nil) {
			t.Fatal("camera permission denial was not reported")
		}
	}
}
