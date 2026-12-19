package desktop

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"gcode/internal/assets"
	"gcode/internal/contracts"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pairingConnections is the typed command channel the settings page needs:
// saved connection state, the disconnect command, and the pairing exchange.
type pairingConnections struct {
	info       contracts.ConnectionInfo
	configured []contracts.ConnectionInput
	paired     []pairingCall
	pairInfo   contracts.ConnectionInfo
	pairErr    error
}

type pairingCall struct {
	address, code, name string
}

func (f *pairingConnections) ConnectionInfo(context.Context) (contracts.ConnectionInfo, error) {
	return f.info, nil
}

func (f *pairingConnections) ConfigureConnection(_ context.Context, input contracts.ConnectionInput) error {
	f.configured = append(f.configured, input)
	f.info.Enabled, f.info.Pending = input.Enabled, true
	return nil
}

func (f *pairingConnections) PairDevice(_ context.Context, input contracts.PairDeviceInput) (contracts.ConnectionInfo, error) {
	f.paired = append(f.paired, pairingCall{input.Address, input.PairingCode, input.DeviceName})
	if f.pairErr != nil {
		return contracts.ConnectionInfo{}, f.pairErr
	}
	f.info = f.pairInfo
	return f.pairInfo, nil
}

// staticTokenConnections deliberately lacks the pairing command: the entry must
// stay closed instead of the page inventing its own HTTP exchange.
type staticTokenConnections struct{ info contracts.ConnectionInfo }

func (f *staticTokenConnections) ConnectionInfo(context.Context) (contracts.ConnectionInfo, error) {
	return f.info, nil
}

func (f *staticTokenConnections) ConfigureConnection(context.Context, contracts.ConnectionInput) error {
	return nil
}

func pairingTestApp(t *testing.T, connections contracts.ConnectionSettingsService) *App {
	t.Helper()
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	backend := desktopCore(t)
	settings := desktopSnapshot(t, backend).Settings
	settings.General.Language = "en"
	desktopExecute(t, backend, contracts.Command{Kind: "settings.update", Settings: &settings})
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

func connectedFixture() *pairingConnections {
	return &pairingConnections{
		info: contracts.ConnectionInfo{
			URL:       "https://host.example:27655",
			ActiveURL: "https://host.example:27655",
			Enabled:   true,
			HasToken:  true,
		},
		pairInfo: contracts.ConnectionInfo{
			URL:      "https://next.example:27655",
			Enabled:  true,
			HasToken: true,
			Pending:  true,
		},
	}
}

func TestRemoteConnectionSettingsShowsStatusAndPairingActions(t *testing.T) {
	connections := connectedFixture()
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
	connections := connectedFixture()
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
	connections := connectedFixture()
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
	if app.runtimeUI.remoteURL != connections.info.URL {
		t.Fatalf("pairing draft did not start from the saved address: %q", app.runtimeUI.remoteURL)
	}
	clickDialogButton(t, tt, "Connect")
	if len(connections.paired) != 0 {
		t.Fatalf("empty pairing code reached the host: %+v", connections.paired)
	}
	if !tt.HasText("Enter the 8-character pairing code.") {
		t.Fatalf("rejected pairing code is not visible: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Connect to another device"); !ok {
		t.Fatal("rejecting the code closed the dialog")
	}
}

func TestPairingSubmitSendsCodeAndSavesDevice(t *testing.T) {
	connections := connectedFixture()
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
	if len(connections.paired) != 1 {
		t.Fatalf("pairing command: %+v", connections.paired)
	}
	call := connections.paired[0]
	if call.address != "https://host.example:27655" || call.code != "abcd2345" || call.name != localDeviceName() {
		t.Fatalf("pairing command lost the form: %+v", call)
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Connect to another device"); ok {
		t.Fatal("a successful pairing left the dialog open")
	}
	if !reflect.DeepEqual(app.runtimeUI.connection, connections.pairInfo) {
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
	connections := connectedFixture()
	connections.pairErr = errors.New("remote host returned HTTP 401: pairing-code-invalid")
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
	if !tt.HasText("pairing-code-invalid") {
		t.Fatalf("host rejection is hidden from the user: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Connect to another device"); !ok {
		t.Fatal("a failed pairing closed the dialog before retrying")
	}
	if !reflect.DeepEqual(app.runtimeUI.connection, connections.info) {
		t.Fatalf("a failed pairing changed the saved connection: %+v", app.runtimeUI.connection)
	}
}

func TestDisconnectDisablesSavedConnectionAfterRestart(t *testing.T) {
	connections := connectedFixture()
	app := pairingTestApp(t, connections)
	tt := remoteConnectionTester(app, 900, 720)
	if err := tt.Click("Disconnect"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(connections.configured) != 1 {
		t.Fatalf("disconnect command: %+v", connections.configured)
	}
	input := connections.configured[0]
	if input.Enabled || !input.PreserveToken || input.URL != "https://host.example:27655" {
		t.Fatalf("disconnect must keep the paired device token: %+v", input)
	}
	if !tt.HasText("Restart the desktop app to apply the connection change. Host tasks continue running.") {
		t.Fatalf("disconnect does not explain the restart boundary: %v", tt.Texts())
	}
}

func TestPairingEntryNeedsThePairingCommand(t *testing.T) {
	connections := &staticTokenConnections{info: contracts.ConnectionInfo{URL: "https://host.example:27655", Enabled: true}}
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
