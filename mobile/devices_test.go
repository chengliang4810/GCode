package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/relay"
	"gcode/internal/remote"
)

func TestPairingNoticeStaysInTheFormAndRestoresSettingsNotice(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSettings
	a.notice = "The selected host is reconnecting."
	a.startPairing()
	a.connect()

	want := a.t("Enter the host address: wss://relay.example:27656#host-id, or https://host.example:27655 for a direct debug connection.")
	if a.phone.pairingNotice != want || a.notice != "The selected host is reconnecting." {
		t.Fatalf("empty address notice = %q, global notice = %q, want form-only validation", a.phone.pairingNotice, a.notice)
	}

	tt := build(t, a)
	if !tt.HasText(want) {
		t.Fatalf("pairing form does not show its validation notice: %v", tt.Texts())
	}

	a.phone.panelOpen.Set(false)
	tt = build(t, a)
	if tt.HasText(want) || !tt.HasText("The selected host is reconnecting.") {
		t.Fatalf("closing pairing leaked the form notice or lost the Settings notice: %v", tt.Texts())
	}

	a.startPairing()
	if a.phone.pairingNotice != "" || a.notice != "The selected host is reconnecting." {
		t.Fatalf("new pairing form retained a notice: form=%q global=%q", a.phone.pairingNotice, a.notice)
	}
	a.host = "https://host.example:27655"
	a.connect()
	if got := a.phone.pairingNotice; got != a.t("This phone is not paired with this host: enter the pairing code the host shows you.") {
		t.Fatalf("corrected address notice = %q", got)
	}
	if a.notice != "The selected host is reconnecting." {
		t.Fatalf("correcting the form changed the global Settings notice: %q", a.notice)
	}
}

func TestMobileRePairingReplacesTheRouteForTheSameDevice(t *testing.T) {
	const oldRoute = "https://desktop.example:27655"
	const newRoute = "wss://relay.example:27656#desktop-id"
	saved := bindings{
		Selected: oldRoute,
		Hosts: []credentials{
			{Host: oldRoute, ID: "desktop-id", Token: "previous-token", Name: "Work desktop"},
			{Host: "wss://relay.example:27656#linux-id", ID: "linux-id", Token: "unrelated-token", Name: "Linux"},
		},
	}
	saved.put(credentials{Host: newRoute, ID: "desktop-id", Token: "new-token", Name: "DESKTOP"})
	if saved.Selected != newRoute || len(saved.Hosts) != 2 {
		t.Fatalf("selected route = %s, saved devices = %d", saved.Selected, len(saved.Hosts))
	}
	if host, found := saved.get(newRoute); !found || host.ID != "desktop-id" || host.Token != "new-token" || host.Name != "Work desktop" {
		t.Fatal("changing route did not update the original binding")
	}
	if _, found := saved.get(oldRoute); found || saved.Hosts[1].ID != "linux-id" {
		t.Fatal("changing route left an old entry or altered the unrelated device")
	}
}

func TestPairedDeviceQualifierDistinguishesRepeatedNames(t *testing.T) {
	a := newApp()
	public := "wss://relay.example:27656#public"
	test := "wss://relay.example:27656#test"
	forward := "ws://localhost:27658#test@sha256=" + strings.Repeat("a", 64)
	otherPin := "ws://localhost:27658#test@sha256=" + strings.Repeat("b", 64)
	desktop := "https://workstation.example:27655"
	a.bindings = bindings{
		Selected: test,
		Hosts: []credentials{
			{Host: public, Name: "VM-0-7-debian", Token: "public-token"},
			{Host: test, Name: "VM-0-7-debian", Token: "test-token"},
			{Host: forward, Name: "vm-0-7-debian", Token: "forward-token"},
			{Host: otherPin, Name: "VM-0-7-debian", Token: "other-token"},
			{Host: desktop, Name: "Desktop", Token: "desktop-token"},
		},
	}
	want := []string{
		"relay.example:27656#public",
		"relay.example:27656#test",
		"localhost:27658#test",
		"localhost:27658#test (2)",
		"",
	}
	for i, device := range a.devices() {
		host := a.bindings.Hosts[i]
		if device.Qualifier != want[i] {
			t.Errorf("row %d qualifier = %q, want %q", i, device.Qualifier, want[i])
		}
		if device.ID != host.Host || device.Name != host.Name || device.Selected != (host.Host == test) {
			t.Errorf("row %d should retain the original binding ID, name and selection", i)
		}
	}
	if a.deviceLabel() != "VM-0-7-debian" {
		t.Errorf("selected name = %q", a.deviceLabel())
	}
}

func TestMobileDevicesKeepIndependentBindingsAndRestoreSelection(t *testing.T) {
	// x509.SetFallbackRoots affects the whole process and can be called only once.
	if os.Getenv("GCODE_TEST_MOBILE_RELAY") != "1" {
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		probe := exec.CommandContext(t.Context(), executable, "-test.run", "^"+t.Name()+"$", "-test.timeout=2m")
		probe.Env = append(os.Environ(), "GCODE_TEST_MOBILE_RELAY=1", "GODEBUG="+os.Getenv("GODEBUG")+",x509usefallbackroots=1")
		if output, err := probe.CombinedOutput(); err != nil {
			t.Fatalf("paired devices: %v\n%s", err, output)
		}
		return
	}

	directory := t.TempDir()
	previousPath := appPath
	appPath = func(mygo.PathName) (string, error) { return directory, nil }
	t.Cleanup(func() { appPath = previousPath })
	certificate, _ := selfSigned(t, "127.0.0.1")
	relayCertificate, roots := selfSigned(t, "127.0.0.1")
	x509.SetFallbackRoots(roots)

	const password = "fixture-password"
	relayServer, err := relay.NewServer(relay.Options{Password: password})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := relayServer.Handler()
	if err != nil {
		t.Fatal(err)
	}
	endpoint := httptest.NewUnstartedServer(handler)
	endpoint.TLS = &tls.Config{Certificates: []tls.Certificate{relayCertificate}, MinVersion: tls.VersionTLS12}
	endpoint.StartTLS()
	t.Cleanup(endpoint.Close)
	t.Cleanup(relayServer.Hub().Close)
	relayURL := "wss" + strings.TrimPrefix(endpoint.URL, "https")

	startHost := func(name string) (string, string) {
		t.Helper()
		directory := t.TempDir()
		identity, err := remote.EnsureHostIdentity(directory)
		if err != nil {
			t.Fatal(err)
		}
		devices, err := remote.OpenDevices(directory)
		if err != nil {
			t.Fatal(err)
		}
		fixture := &relayFixture{wsURL: relayURL, hostID: identity.ID, identity: identity, devices: devices, dialOptions: relay.DialOptions{Timeout: 15 * time.Second, Password: password}}
		core := openMobileHost(t)
		prepareMobileHost(t, core)
		var connection *relay.Conn
		handler, err := remote.Server{
			Core: core, Devices: fixture.devices,
			Meta: remote.HostMeta{ID: fixture.hostID, Name: name}, BootID: name,
			OnDevicesChanged: func() {
				if err := connection.SyncGrants(fixture.devices.RelayGrants()); err != nil {
					t.Error(err)
				}
			},
		}.Handler()
		if err != nil {
			t.Fatal(err)
		}
		connection = serveHost(t, fixture, handler, certificate)
		code, _, err := fixture.devices.RefreshLocalPairingCode()
		if err != nil {
			t.Fatal(err)
		}
		return fixture.address(t, certificate), code
	}
	first, firstCode := startHost("Desktop host")
	second, secondCode := startHost("Linux host")
	phone := newApp()
	t.Cleanup(func() { phone.link.stop() })
	pair := func(address, code, name string, first bool) {
		t.Helper()
		phone.host, phone.code = "", ""
		tt := ui.NewTester(func() { phone.connectionCard(phone.phoneTokens()) }, 360, 760)
		tt.SetClipboard("  gcode://connect?" + url.Values{
			"host": {address}, "code": {code},
		}.Encode() + "\n")
		tt.Frame()
		paste := buttonBox(t, tt, phone.t("Paste pairing link"))
		tt.ClickAt(ui.Point{X: paste.X + paste.W/2, Y: paste.Y + paste.H/2})
		tt.Frame()
		target, err := parseTarget(address)
		if err != nil {
			t.Fatal(err)
		}
		if _, paired := phone.bindings.get(target.raw); paired || phone.host != target.raw || phone.code != code {
			t.Fatal("paste did not prefill the form without pairing")
		}
		connect := buttonBox(t, tt, phone.t("Connect"))
		if first {
			phone.relayPassword = "wrong-password"
			tt.ClickAt(ui.Point{X: connect.X + connect.W/2, Y: connect.Y + connect.H/2})
			tt.Frame()
			if phone.phone.pairingNotice != phone.t("Enter or update the relay access password.") || phone.code != code || len(phone.devices()) != 0 {
				t.Fatalf("wrong password did not leave the invitation ready to retry: %q", phone.phone.pairingNotice)
			}
			phone.relayPassword = password
		}
		tt.ClickAt(ui.Point{X: connect.X + connect.W/2, Y: connect.Y + connect.H/2})
		tt.Frame()
		if !phone.link.connected() || phone.deviceLabel() != name {
			t.Fatalf("pair %q: selected %q, notice %q", name, phone.deviceLabel(), phone.notice)
		}
	}
	pair(first, firstCode, "Desktop host", true)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	firstOnly, err := phone.link.sendFirst(ctx, contracts.SendMessage{RequestID: "phone-desktop-fixture", Text: "Desktop host only"})
	if err != nil {
		t.Fatal(err)
	}
	phone.open(firstOnly)
	phone.conversationNavigation(firstOnly).draftSignal().Set("desktop draft")
	pair(strings.Replace(second, "#", "/#", 1), secondCode, "Linux host", false)
	saved, err := readBindings()
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.RelayPasswords) != 1 || saved.RelayPasswords[relayURL] != password ||
		len(saved.Hosts) != 2 || saved.Hosts[0].Token == saved.Hosts[1].Token {
		t.Fatal("the two hosts must share one relay password and keep distinct device tokens")
	}
	if _, ok := phone.link.session(firstOnly); ok || phone.openSession != "" || phone.conversationNavigation(firstOnly).draftSignal().Peek() != "" {
		t.Fatal("switching hosts exposed the previous host's session or draft")
	}
	if devices := phone.devices(); len(devices) != 2 || devices[0].Selected || !devices[1].Selected {
		t.Fatalf("pairing the second host produced unexpected devices: %+v", devices)
	}
	phone.refreshDevicePresence()
	if devices := phone.devices(); len(devices) != 2 || devices[0].Phase != phaseLive || devices[1].Phase != phaseLive {
		t.Fatalf("online devices missed the inactive but reachable host: %+v", devices)
	}
	if err := probeDevice(ctx, credentials{Host: first, Token: strings.Repeat("x", 32)}, saved.RelayPasswords); err == nil {
		t.Fatal("a host that rejects this device's token was counted as online")
	}
	phone.renameDevice(first, "Dev workstation")
	phone.selectDevice(first)
	if !phone.link.connected() || phone.deviceLabel() != "Dev workstation" {
		t.Fatalf("switch back: selected %q, notice %q", phone.deviceLabel(), phone.notice)
	}
	if _, ok := phone.link.session(firstOnly); !ok {
		t.Fatal("switching back did not restore the owning host's session")
	}
	if phone.openSession != firstOnly || phone.conversationNavigation(firstOnly).draftSignal().Peek() != "desktop draft" {
		t.Fatal("the desktop conversation and its draft were not restored")
	}
	phone.selectDevice(second)
	if !phone.link.connected() || phone.deviceAddress != second {
		t.Fatalf("switch to second host: connected=%v, notice=%q", phone.link.connected(), phone.notice)
	}
	firstBinding, _ := saved.get(first)
	sample := loadHomeDevice(firstBinding, saved.RelayPasswords)
	var found bool
	for _, project := range sample.projects {
		for _, row := range project.Sessions {
			found = found || row.ID == firstOnly
		}
	}
	if !sample.online || !found {
		t.Fatalf("home projection did not read the inactive host: online=%v projects=%v", sample.online, len(sample.projects))
	}
	phone.openHomeTarget(homeTarget{device: first, session: firstOnly})
	if phone.deviceAddress != first || phone.openSession != firstOnly || phone.home.jump != (homeTarget{}) {
		t.Fatalf("home row did not open the owning session: selected=%v session=%v jump pending=%v notice=%q", phone.deviceAddress == first, phone.openSession == firstOnly, phone.home.jump != (homeTarget{}), phone.notice)
	}
	phone.selectDevice(second)
	phone.link.stop()

	reopened := newApp()
	t.Cleanup(func() { reopened.link.stop() })
	target, ok := parseNotificationID(notificationID(first, runNotice{sessionID: firstOnly, kind: noticeCompleted}))
	if !ok {
		t.Fatal("invalid notification route")
	}
	reopened.notifications.pendingOpen = &target
	reopened.startDevices()
	if reopened.openSession != firstOnly || reopened.notifications.pendingOpen != nil {
		t.Fatal("cold notification click did not open the conversation on its owning device")
	}
	if !reopened.link.connected() || reopened.deviceLabel() != "Dev workstation" {
		t.Fatalf("restart: selected %q, notice %q", reopened.deviceLabel(), reopened.notice)
	}
	reopened.removeDevice(first)
	if len(reopened.devices()) != 1 || reopened.deviceLabel() != "Linux host" || !reopened.link.connected() {
		t.Fatalf("remove active host: selected %q, notice %q", reopened.deviceLabel(), reopened.notice)
	}
	if client, err := newLink().open(ctx, first, "", "", ""); err == nil {
		_ = client.Close()
		t.Fatal("the removed host's credentials were still available")
	}
}
