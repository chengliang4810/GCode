package main

import (
	"net/http/httptest"
	"testing"

	"gcode/internal/appconfig"
	"gcode/internal/contracts"
	"gcode/internal/desktop"
	"gcode/internal/engine"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

func TestDesktopDeviceSelectionPreparesIndependentViewsAndKeepsLocalCore(t *testing.T) {
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager, err := appconfig.OpenConnections(store)
	if err != nil {
		t.Fatal(err)
	}
	local, err := engine.Open(engine.Options{Storage: store, LocalDesktop: true})
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	var active *desktop.App
	selection := newDesktopDeviceSelection(manager, local, &active, desktop.Options{Connections: manager})
	defer selection.Close()
	host := func(id, title string) *httptest.Server {
		t.Helper()
		remoteStore, err := storage.Open(storage.Options{Directory: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = remoteStore.Close() })
		core, err := engine.Open(engine.Options{Storage: remoteStore})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = core.Close() })
		if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create", Name: title}); err != nil {
			t.Fatal(err)
		}
		devices, err := remote.OpenDevices(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		code, _, err := devices.BootstrapCode()
		if err != nil {
			t.Fatal(err)
		}
		handler, err := (remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: id, Name: title}}).Handler()
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		if _, err := manager.PairDevice(t.Context(), contracts.PairDeviceInput{Address: server.URL, PairingCode: code, DeviceName: "Desktop"}); err != nil {
			t.Fatal(err)
		}
		return server
	}
	first := host("first", "First device")
	second := host("second", "Second device")
	check := func(address, title, unwanted string) {
		t.Helper()
		result := selection.prepare(address)
		if result.err != nil {
			t.Fatal(result.err)
		}
		defer func() { <-result.app.RetireDeviceView() }()
		var found, foreign bool
		for _, session := range result.app.Snapshot().Sessions {
			found = found || session.Title == title
			foreign = foreign || session.Title == unwanted
		}
		if !found || foreign {
			t.Fatalf("wrong device projection for %q: found=%t foreign=%t", title, found, foreign)
		}
	}
	check(second.URL, "Second device", "First device")
	check(first.URL, "First device", "Second device")
	second.Close()
	if result := selection.prepare(second.URL); result.err == nil {
		<-result.app.RetireDeviceView()
		t.Fatal("offline device replaced the current selection")
	}
	if selected := manager.Credentials().URL; selected != first.URL {
		t.Fatal("failed selection replaced the saved device")
	}
	result := selection.prepare("")
	if result.err != nil {
		t.Fatal(result.err)
	}
	<-result.app.RetireDeviceView()
	if _, err := local.Bootstrap(t.Context()); err != nil {
		t.Fatalf("retiring a local view closed the core: %v", err)
	}
}
