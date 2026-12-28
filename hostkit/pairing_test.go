package hostkit

import (
	"strings"
	"testing"

	"gcode/internal/pairinvite"
	"gcode/internal/remote"
)

func TestMobilePairingQR(t *testing.T) {
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"https://192.168.1.20:27655#sha256=" + strings.Repeat("a", 64), "wss://relay.example#abc123"} {
		invitation, err := pairinvite.Issue(devices, "开发电脑", target)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pairinvite.QR(invitation.Link); err != nil {
			t.Fatal(err)
		}
		if !IsPairingQR(invitation.Link) {
			t.Fatal("desktop QR rejected")
		}
	}
	for _, raw := range []string{"https://example.com", "gcode://connect?host=https://example.com", "gcode://connect?host=http://example.com&code=x", "gcode://connectx?host=https://example.com&code=x"} {
		if IsPairingQR(raw) {
			t.Fatal("invalid QR accepted")
		}
	}
}
