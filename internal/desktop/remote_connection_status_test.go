package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestRemoteConnectionStatusFollowsConnectionEvents(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.Notifications = contracts.NotificationSettings{}
	tt := ui.NewTester(a.View, 900, 700)
	const lost = "Remote connection lost"
	a.applyEvent(contracts.Event{Kind: "connection.disconnected"})
	tt.Frame()
	if _, visible := tt.AccessByRole(ui.RoleAlert, lost); visible {
		t.Fatal("a local conversation displayed a remote disconnection")
	}
	info := a.runtimeUI.connection
	info.ActiveURL = "https://fixture.invalid"
	a.setConnectionInfo(info)
	tt.Frame()
	if _, visible := tt.AccessByRole(ui.RoleAlert, lost); !visible {
		t.Fatal("a foreground remote conversation hid the disconnection")
	}
	if err := tt.Click("Device settings"); err != nil {
		t.Fatal(err)
	}
	if a.route != "settings" || a.section != "Devices" {
		t.Fatalf("the recovery action opened %s/%s", a.route, a.section)
	}
	a.applyEvent(contracts.Event{Kind: "connection.connected"})
	tt.Frame()
	if _, visible := tt.AccessByRole(ui.RoleAlert, lost); visible || a.remoteConnectionStatusVisible() {
		t.Fatal("the recovered connection kept the disconnect alert")
	}
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Remote connection restored"); !ok {
		t.Fatal("the recovered connection was not announced")
	}
	until := a.latestToast().until
	a.applyEvent(contracts.Event{Kind: "connection.connected"})
	if !a.latestToast().until.Equal(until) {
		t.Fatal("a repeated connected event announced the same recovery")
	}
}
