package pairinvite

import (
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/remote"
)

func TestLocalInviteRefreshAndScope(t *testing.T) {
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	address := "https://192.168.1.20:27655#sha256=" + strings.Repeat("a", 64)
	issue := func() contracts.ConnectLink {
		t.Helper()
		invite, err := Issue(devices, "测试机", address)
		if err != nil {
			t.Fatal(err)
		}
		link, ok := contracts.ParseConnectLink(invite.Link)
		if !ok || link.Host != address || link.Name != "测试机" || !invite.ExpiresAt.After(time.Now()) {
			t.Fatalf("unexpected invitation: name=%q host=%q expires=%v", link.Name, link.Host, invite.ExpiresAt)
		}
		if matrix, err := QR(invite.Link); err != nil || len(matrix) == 0 {
			t.Fatalf("could not encode the same link as QR: %v", err)
		}
		return link
	}
	stale := issue()
	first := issue()
	if _, _, err := devices.Pair(stale.Code, "Old link"); err == nil {
		t.Fatal("refresh kept old invitation alive")
	}
	admin, _, err := devices.Pair(first.Code, "Phone")
	if err != nil || admin.Scope != hostauth.Admin {
		t.Fatalf("first binding: scope=%q, err=%v", admin.Scope, err)
	}
	if _, _, err := devices.Pair(first.Code, "Duplicate"); err == nil {
		t.Fatal("used invitation accepted a second time")
	}
	next := issue()
	control, _, err := devices.Pair(next.Code, "Desktop")
	if err != nil || control.Scope != hostauth.Control {
		t.Fatalf("second binding: scope=%q, err=%v", control.Scope, err)
	}
}

func TestLocalInviteRejectsUnreachableDirectAddresses(t *testing.T) {
	for _, address := range []string{"https://localhost", "https://127.0.0.1:27655", "https://[::]", "https://0.0.0.0", "http://192.168.1.20"} {
		if _, err := DirectAddress(address); err == nil {
			t.Errorf("accepted %q", address)
		}
	}
}

func TestDefaultSharingLANAddress(t *testing.T) {
	v4 := "https://192.168.1.20:27655"
	v6 := "https://[fd12::1]:27655"
	public := "https://203.0.113.10:27655"
	for _, test := range []struct {
		addresses []string
		want      string
	}{
		{[]string{public, v6, v4}, v4}, {[]string{public, v6}, v6},
		{[]string{"https://127.0.0.1:27655", public}, ""}, {nil, ""},
	} {
		got, err := chooseLANAddress(test.addresses)
		if got != test.want || (err != nil) != (test.want == "") {
			t.Fatalf("got %q %v, want %q", got, err, test.want)
		}
	}
}
