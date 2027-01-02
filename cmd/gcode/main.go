package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"gcode/internal/appconfig"
	"gcode/internal/applog"
	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/desktop"
	"gcode/internal/githubaccess"
	gcodehost "gcode/internal/host"
	"gcode/internal/i18n"
	"gcode/internal/storage"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

func enforceSingleInstance() bool {
	return os.Getenv("GCODE_ALLOW_MULTIPLE_INSTANCE") != "1" &&
		(mygo.App.IsPackaged() || os.Getenv("GCODE_ENFORCE_SINGLE_INSTANCE") == "1")
}

type desktopLaunch struct {
	route, stateDir, connect, tokenFile string
	language, appearance, themeID       string
	local                               bool
	width, height                       int
	hostRelay                           desktopHostRelayOptions
}

func parseDesktopLaunch() (desktopLaunch, error) {
	var options desktopLaunch
	flag.StringVar(&options.route, "route", "chat", "Initial route: chat, chat/<id>, settings/<section>")
	flag.StringVar(&options.stateDir, "data-dir", "", "Fixed configuration/profile directory (default "+storage.DefaultDirectory+"); runtime root is selected in settings")
	flag.StringVar(&options.connect, "connect", "", "Connect to a GCode host: wss://relay.example:27656#host-id through the relay (default), or https://host:27655 for direct debugging")
	flag.StringVar(&options.tokenFile, "token-file", "", "File containing the remote host API token")
	flag.BoolVar(&options.local, "local", false, "Use the local Go engine and disable the saved remote connection")
	flag.StringVar(&options.language, "language", "", "Interface language override: zh-CN, en")
	flag.StringVar(&options.appearance, "appearance", "", "Appearance override: light, dark, system")
	flag.StringVar(&options.themeID, "theme", "", "Exact built-in theme variant ID")
	flag.IntVar(&options.width, "width", 1320, "Window client width in logical pixels")
	flag.IntVar(&options.height, "height", 880, "Window client height in logical pixels")
	options.hostRelay.addFlags()
	flag.Parse()
	if err := options.hostRelay.validate(); err != nil {
		return options, err
	}
	if options.width < 900 || options.height < 600 {
		return options, errors.New("window minimum is 900x600")
	}
	if options.local && options.connect != "" {
		return options, errors.New("--local and --connect are mutually exclusive")
	}
	return options, nil
}

func (options desktopLaunch) connectToHost(manager *appconfig.Connections) error {
	if options.connect != "" {
		token, err := os.ReadFile(options.tokenFile)
		if err != nil {
			return err
		}
		return manager.ConfigureConnection(context.Background(), contracts.ConnectionInput{URL: options.connect, Token: strings.TrimSpace(string(token)), Enabled: true})
	}
	if options.local {
		cfg := manager.Credentials()
		return manager.ConfigureConnection(context.Background(), contracts.ConnectionInput{URL: cfg.URL, Enabled: false, PreserveToken: true})
	}
	return nil
}

func (options desktopLaunch) configureAppearance(backend contracts.Service) error {
	if options.language != "" && options.language != "zh-CN" && options.language != "en" {
		return errors.New("language must be zh-CN or en")
	}
	if options.appearance != "" || options.themeID != "" || options.language != "" {
		s, err := backend.Snapshot(context.Background())
		if err != nil {
			return err
		}
		if options.language != "" {
			s.Settings.General.Language = options.language
		}
		if options.appearance != "" {
			s.Settings.Appearance.Mode = options.appearance
			s.Settings.Appearance.ThemeID = ""
		}
		if options.themeID != "" {
			found := false
			for _, variant := range design.Themes() {
				if variant.ID == options.themeID {
					found = true
					s.Settings.Appearance.Mode = variant.Appearance
					s.Settings.Appearance.ThemeID = variant.ID
					break
				}
			}
			if !found {
				return fmt.Errorf("unknown theme variant %q", options.themeID)
			}
		}
		if err := backend.UpdateSettings(context.Background(), contracts.UpdateSettings{Settings: &s.Settings}); err != nil {
			return err
		}
	}
	return nil
}

func runDesktop(options desktopLaunch) error {
	updater.SetHTTPClient(githubaccess.Client())
	shutdown := newShutdownDeadline(desktopShutdownTimeout, forceDesktopShutdown)
	defer shutdown.Stop()
	mygo.App.SetName("GCode")
	if enforceSingleInstance() && !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	if err := assets.RegisterFonts(); err != nil {
		return fmt.Errorf("register fonts: %w", err)
	}
	store, err := storage.Open(storage.Options{Directory: options.stateDir})
	if err != nil {
		return fmt.Errorf("open storage: %w", err)
	}
	defer store.Close()
	stopLogging, err := applog.StartRuntime(store, os.Stderr)
	if err != nil {
		return fmt.Errorf("start runtime logging: %w", err)
	}
	defer stopLogging()
	connectionManager, err := appconfig.OpenConnections(store)
	if err != nil {
		return fmt.Errorf("open connections: %w", err)
	}
	if err := options.connectToHost(connectionManager); err != nil {
		return fmt.Errorf("configure host connection: %w", err)
	}
	hostRelay := options.hostRelay
	localCore, err := gcodehost.Open(gcodehost.Options{
		Storage:         store,
		CredentialPaths: []string{hostRelay.privateKey, hostRelay.passwordFile, hostRelay.pairCodeFile, options.tokenFile},
	})
	if err != nil {
		return fmt.Errorf("open local host: %w", err)
	}
	var backend contracts.Service = localCore
	cfg := connectionManager.Credentials()
	viewingRemote := cfg.Enabled
	if viewingRemote {
		connectionManager.Activate(cfg.URL)
		backend, err = openRemoteBackend(cfg.URL, cfg.Token, cfg.RelayPassword)
		if err != nil {
			return fmt.Errorf("open remote host: %w", err)
		}
	}
	sharing, err := openDesktopSharing(store, localCore, hostRelay)
	if err != nil {
		return fmt.Errorf("open desktop sharing: %w", err)
	}
	stopPerformance := applog.StartPerformance()
	if err := options.configureAppearance(backend); err != nil {
		return fmt.Errorf("configure appearance: %w", err)
	}
	mygo.Use(updater.Plugin)
	localDrafts := desktop.OpenMessageDrafts(filepath.Join(store.Directory(), "desktop-message-drafts.json"))
	desktopOptions := desktop.Options{
		BrowserDirectory:        store.Directory(),
		Connections:             connectionManager,
		OnCloseStart:            func() { shutdown.Start(); stopPerformance() },
		PerformanceLogDirectory: filepath.Join(store.Directory(), "logs"),
		CapturePerformance:      func(ctx context.Context) (string, error) { return applog.CapturePerformance(ctx, store) },
		LocalSharing:            sharing,
		IssuePairingInvitation:  sharing.Invite,
		CheckForUpdates:         updater.CheckForUpdates,
		UpdateStatus:            ui.NewSignal(desktop.UpdateStatus{}),
		MessageDrafts:           localDrafts,
	}
	var app *desktop.App
	selection := newDesktopDeviceSelection(connectionManager, localCore, &app, desktopOptions)
	bootstrapCtx, cancelBootstrap := context.WithTimeout(context.Background(), 15*time.Second)
	app, err = desktop.NewWithOptions(backend, selection.viewOptions(bootstrapCtx, viewingRemote))
	cancelBootstrap()
	if err != nil && viewingRemote {
		log.Printf("selected device unavailable, opening this device: %v", err)
		_ = backend.Close()
		connectionManager.Activate("")
		app, err = desktop.NewWithOptions(localCore, selection.viewOptions(selection.ctx, false))
	}
	if err != nil {
		return fmt.Errorf("create desktop app: %w", err)
	}
	finishClose := sync.OnceFunc(func() {
		stopPerformance()
		selection.Close()
		sharing.Close()
		app.Close()
		_ = localCore.Close()
		stopLogging()
		_ = store.Close()
	})
	defer finishClose()
	if err := configureNativeDirectories(store.ConfigDirectory(), store.Directory()); err != nil {
		return fmt.Errorf("configure native directories: %w", err)
	}
	mygo.App.SetLanguages("zh-Hans", "en")
	mygo.App.SetLocale(i18n.Native(app.Snapshot().Settings.General.Language))
	mygo.Theme.SetSource(mygo.ThemeSource(app.Snapshot().Settings.Appearance.Mode))
	// MyGo starts the replacement process after OnQuit, before Run returns.
	// Release the local profile lock before that process opens the same data.
	mygo.App.OnQuit(finishClose)
	mygo.App.WhenReady(func() {
		// Startup allocates window buffers, catalogs and the first transcript
		// in bursts; once the first frames settle, hand the free spans back to
		// the OS instead of keeping them resident until memory pressure.
		go func() {
			time.Sleep(20 * time.Second)
			debug.FreeOSMemory()
		}()
		updateMenu := func() {
			appMenu := &mygo.MenuItem{Role: mygo.RoleAppMenu}
			if desktopOptions.CheckForUpdates != nil {
				appMenu = &mygo.MenuItem{Label: "GCode", Submenu: []*mygo.MenuItem{
					{Role: mygo.RoleAbout}, updater.MenuItem(), mygo.Separator(),
					{Role: mygo.RoleServices}, mygo.Separator(),
					{Role: mygo.RoleHide}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide},
					mygo.Separator(), {Role: mygo.RoleQuit},
				}}
			}
			mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
				appMenu, {Label: i18n.In(mygo.App.Locale(), "File"), Submenu: []*mygo.MenuItem{
					{Label: i18n.In(mygo.App.Locale(), "New session"), Accelerator: "CmdOrCtrl+N", Click: func(_ *mygo.MenuItem, _ *mygo.Window) { app.NewConversation() }},
					{Label: i18n.In(mygo.App.Locale(), "Settings"), Accelerator: "CmdOrCtrl+,", Click: func(_ *mygo.MenuItem, _ *mygo.Window) { app.OpenRoute("settings") }},
					{Role: mygo.RoleClose},
				}},
				{Role: mygo.RoleEditMenu}, {Role: mygo.RoleWindowMenu},
			}))
		}
		updateMenu()
		mygo.App.OnLocaleChanged(func(string) { updateMenu() })
		window := mygo.NewWindow(mygo.WindowOptions{Title: "GCode", Width: options.width, Height: options.height, MinWidth: 900, MinHeight: 600, UseContentSize: true,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 38, HideWindowButtons: desktop.HideNativeWindowButtons, TrafficLightPosition: &mygo.Point{X: 14, Y: 14}, Vibrancy: app.NativeVibrancy(),
			Content: ui.View(selection.View), StateKey: "gcode-main"})
		selection.window = window
		refreshUpdate := func() {
			window.Update(func() {
				checking, version := updater.CheckStatus()
				desktopOptions.UpdateStatus.Set(desktop.UpdateStatus{Checking: checking, Version: version})
			})
		}
		window.OnClosed(updater.OnChange(refreshUpdate))
		window.OnClosed(updater.OnCheckingChange(refreshUpdate))
		refreshUpdate()
		// Start before native window/WebView destruction as well as backend
		// cleanup. OnCloseStart is also used by headless/direct Close paths.
		window.OnClose(func(*mygo.CloseEvent) { shutdown.Start() })
		if err := app.Attach(window); err != nil {
			log.Print(err)
			window.Close()
			return
		}
		if enforceSingleInstance() {
			offSecond := mygo.App.OnSecondInstance(func([]string, string) { window.Focus() })
			window.OnClosed(offSecond)
		}
		window.Update(func() { app.OpenRoute(options.route) })
	})
	if err := mygo.App.Run(); err != nil {
		return fmt.Errorf("run desktop application: %w", err)
	}
	return nil
}
