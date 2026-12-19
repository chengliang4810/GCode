package desktop

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"

	"gcode/internal/appconfig"
	"gcode/internal/contracts"
	"gcode/internal/remote"
	"gcode/internal/storage"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func pairingTestApp(t *testing.T, connections contracts.ConnectionSettingsService) *App {
	t.Helper()
	backend := desktopCore(t)
	settings := desktopSnapshot(t, backend).Settings
	settings.General.Language = "en"
	desktopExecute(t, backend, contracts.UpdateSettings{Settings: &settings})
	app, err := NewWithOptions(backend, Options{Connections: connections})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	return app
}

func remoteConnectionTester(app *App, width, height int) *ui.Tester {
	return localizedRemoteConnectionTester(app, "en", width, height)
}

func localizedRemoteConnectionTester(app *App, language string, width, height int) *ui.Tester {
	tester := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12)).Children(func() { app.runtimeDeviceSettings() })
	}, float32(width), float32(height))
	tester.SetLocale(language)
	return tester
}

func pairedConnections(t *testing.T) (*appconfig.Connections, *storage.Store, *remote.Devices) {
	t.Helper()
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	server := remote.Server{Core: desktopCore(t), Devices: devices, Meta: remote.HostMeta{ID: "desktop-test"}}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	manager, err := appconfig.OpenConnections(store)
	if err != nil {
		t.Fatal(err)
	}
	info, err := manager.PairDevice(context.Background(), contracts.PairDeviceInput{Address: host.URL, PairingCode: code, DeviceName: "current"})
	if err != nil {
		t.Fatal(err)
	}
	manager.Activate(info.URL)
	return manager, store, devices
}

func TestRemoteConnectionSettingsShowsStatusAndPairingActions(t *testing.T) {
	connections, _, _ := pairedConnections(t)
	app := pairingTestApp(t, connections)
	// The two actions stay inside the card at narrow and wide window widths;
	// colours and pixel alignment still need a real window.
	for _, size := range []struct{ w, h int }{{600, 720}, {900, 720}, {1320, 880}} {
		tt := remoteConnectionTester(app, size.w, size.h)
		for _, text := range []string{"Connect to a remote host", "Connected", "Connect device", "Disconnect"} {
			if !tt.HasText(text) {
				t.Fatalf("%d wide: connection status is missing %q: %v", size.w, text, tt.Texts())
			}
		}
		// The static shared token form is gone: pairing replaces it.
		for _, text := range []string{"Remote API token", "Leave empty to keep the saved token", "Connect after restart", "Disconnect after restart"} {
			if tt.HasText(text) {
				t.Fatalf("%d wide: settings still offer the removed static token form %q", size.w, text)
			}
		}
		pair, ok := tt.AccessByRole(ui.RoleButton, "Connect device")
		if !ok {
			t.Fatalf("%d wide: pairing action is not an accessible button", size.w)
		}
		if pair.Disabled {
			t.Fatalf("%d wide: pairing action is disabled for a pairing service", size.w)
		}
		if pair.Bounds.X < 0 || pair.Bounds.X+pair.Bounds.W > float32(size.w) {
			t.Fatalf("%d wide: pairing action escapes the window: %+v", size.w, pair.Bounds)
		}
		disconnect, ok := tt.AccessByRole(ui.RoleButton, "Disconnect")
		if !ok {
			t.Fatalf("%d wide: disconnect action is not an accessible button", size.w)
		}
		if disconnect.Disabled {
			t.Fatalf("%d wide: disconnect action is disabled for a saved connection", size.w)
		}
	}
}

func TestRemoteConnectionSettingsShowsChinesePairingCopy(t *testing.T) {
	connections, _, _ := pairedConnections(t)
	app := pairingTestApp(t, connections)
	tt := localizedRemoteConnectionTester(app, "zh-CN", 900, 720)
	for _, text := range []string{"连接其他设备", "已连接", "连接设备", "断开连接"} {
		if !tt.HasText(text) {
			t.Fatalf("Chinese connection status is missing %q: %v", text, tt.Texts())
		}
	}
	if err := tt.Click("连接设备"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, text := range []string{"配对码", "设备地址", "设备名称", "在另一台设备上打开共享窗口，或运行 gcode-server pair 获取新邀请。"} {
		if !tt.HasText(text) {
			t.Fatalf("Chinese pairing dialog is missing %q: %v", text, tt.Texts())
		}
	}
}

func TestPairingOpensModalWithFocusedAddressAndRejectsEmptyCode(t *testing.T) {
	connections, _, _ := pairedConnections(t)
	app := pairingTestApp(t, connections)
	tt := remoteConnectionTester(app, 900, 720)
	if err := tt.Click("Connect device"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Connect to another device"); !ok {
		t.Fatal("pairing did not open a modal dialog")
	}
	if !tt.Focused("Device address") {
		t.Fatal("pairing dialog did not focus its first field")
	}
	for _, text := range []string{"Pairing code", "Device name"} {
		if !tt.HasText(text) {
			t.Fatalf("pairing dialog is missing %q", text)
		}
	}
	if app.runtimeUI.remoteURL != connections.Credentials().URL {
		t.Fatalf("pairing draft did not start from the saved address: %q", app.runtimeUI.remoteURL)
	}
	before := connections.Credentials()
	clickDialogButton(t, tt, "Connect")
	if connections.Credentials() != before {
		t.Fatal("empty pairing code changed the saved credential")
	}
	if !tt.HasText("Enter the 8-character pairing code.") {
		t.Fatalf("rejected pairing code is not visible: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Connect to another device"); !ok {
		t.Fatal("rejecting the code closed the dialog")
	}
}

func TestPairingSubmitSendsCodeAndSavesDevice(t *testing.T) {
	connections, store, devices := pairedConnections(t)
	before := connections.Credentials()
	connections.Activate("")
	code, _, err := devices.IssueCode()
	if err != nil {
		t.Fatal(err)
	}
	app := pairingTestApp(t, connections)
	tt := remoteConnectionTester(app, 900, 720)
	if err := tt.Click("Connect device"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Pairing code"); err != nil {
		t.Fatal(err)
	}
	tt.Type(code)
	tt.Frame()
	clickDialogButton(t, tt, "Connect")
	reopened, err := appconfig.OpenConnections(store)
	if err != nil {
		t.Fatal(err)
	}
	saved := reopened.Credentials()
	if saved.URL != before.URL || !saved.Enabled || saved.Token == before.Token {
		t.Fatal("pairing did not persist a new credential for the same host")
	}
	device, err := devices.Authorize(saved.Token)
	if err != nil || device.Name != localDeviceName() {
		t.Fatalf("paired device name: %q, error: %v", device.Name, err)
	}
	info, err := reopened.ConnectionInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Connect to another device"); ok {
		t.Fatal("a successful pairing left the dialog open")
	}
	if !reflect.DeepEqual(app.runtimeUI.connection, info) {
		t.Fatalf("saved connection: %+v", app.runtimeUI.connection)
	}
	if !tt.HasText("Restart the desktop app to apply the connection change. Host tasks continue running.") {
		t.Fatalf("saved pairing does not explain the restart boundary: %v", tt.Texts())
	}
	if tt.HasText("Pairing code") {
		t.Fatal("pairing dialog text survived a successful pairing")
	}
}

func TestPairingShowsHostRejectionMessage(t *testing.T) {
	connections, _, _ := pairedConnections(t)
	before, err := connections.ConnectionInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	app := pairingTestApp(t, connections)
	tt := remoteConnectionTester(app, 900, 720)
	if err := tt.Click("Connect device"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Pairing code"); err != nil {
		t.Fatal(err)
	}
	tt.Type("abcd2345")
	tt.Frame()
	clickDialogButton(t, tt, "Connect")
	if !tt.HasText("The pairing code is invalid or expired. Get a new code from the host.") || tt.HasText("pairing-code-invalid") {
		t.Fatalf("host rejection is hidden from the user: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Connect to another device"); !ok {
		t.Fatal("a failed pairing closed the dialog before retrying")
	}
	if !reflect.DeepEqual(app.runtimeUI.connection, before) {
		t.Fatalf("a failed pairing changed the saved connection: %+v", app.runtimeUI.connection)
	}
}

func TestDisconnectDisablesSavedConnectionAfterRestart(t *testing.T) {
	connections, store, _ := pairedConnections(t)
	before := connections.Credentials()
	app := pairingTestApp(t, connections)
	tt := remoteConnectionTester(app, 900, 720)
	if err := tt.Click("Disconnect"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	reopened, err := appconfig.OpenConnections(store)
	if err != nil {
		t.Fatal(err)
	}
	saved := reopened.Credentials()
	if saved.Enabled || saved.URL != before.URL || saved.Token != before.Token {
		t.Fatal("disconnect did not disable the connection while retaining its pairing")
	}
	if !tt.HasText("Restart the desktop app to apply the connection change. Host tasks continue running.") {
		t.Fatalf("disconnect does not explain the restart boundary: %v", tt.Texts())
	}
}

func TestPairingEntryNeedsThePairingCommand(t *testing.T) {
	manager, _, _ := pairedConnections(t)
	connections := struct {
		contracts.ConnectionSettingsService
	}{manager}
	app := pairingTestApp(t, connections)
	tt := remoteConnectionTester(app, 900, 720)
	pair, ok := tt.AccessByRole(ui.RoleButton, "Connect device")
	if !ok || !pair.Disabled {
		t.Fatalf("pairing entry must stay closed without the pairing command: %+v", pair)
	}
	tt.ClickAt(ui.Point{X: pair.Bounds.X + pair.Bounds.W/2, Y: pair.Bounds.Y + pair.Bounds.H/2})
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Connect to another device"); ok {
		t.Fatal("a connection service without pairing opened the pairing form")
	}
}

// clickDialogButton presses the named action inside the modal.
func clickDialogButton(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	modal, ok := tt.AccessByRole(ui.RoleDialog, "")
	if !ok {
		t.Fatal("pairing dialog is missing")
	}
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleButton || info.Name != label {
			continue
		}
		if info.Bounds.Y < modal.Bounds.Y || info.Bounds.Y+info.Bounds.H > modal.Bounds.Y+modal.Bounds.H {
			continue
		}
		tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
		tt.Frame()
		return
	}
	t.Fatalf("dialog has no %q action", label)
}
