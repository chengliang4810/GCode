package main

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/appconfig"
	"gcode/internal/contracts"
	"gcode/internal/desktop"
)

type preparedDeviceView struct {
	app     *desktop.App
	address string
	err     error
}

// desktopDeviceSelection keeps the local engine separate from replaceable
// device views. Only the UI thread installs an app or touches the window.
type desktopDeviceSelection struct {
	connections *appconfig.Connections
	local       desktopLocalCore
	active      **desktop.App
	window      *mygo.Window
	options     desktop.Options
	ctx         context.Context
	cancel      context.CancelFunc
	workers     sync.WaitGroup
	mu          sync.Mutex
	pending     *preparedDeviceView
	closed      bool
	retired     []<-chan struct{}
	generation  *ui.Signal[uint64]
}

type desktopLocalCore interface {
	contracts.Service
	desktop.DeviceLinks
}

func newDesktopDeviceSelection(manager *appconfig.Connections, local desktopLocalCore, app **desktop.App, options desktop.Options) *desktopDeviceSelection {
	ctx, cancel := context.WithCancel(context.Background())
	d := &desktopDeviceSelection{connections: manager, local: local, active: app, ctx: ctx, cancel: cancel, generation: ui.NewSignal(uint64(0))}
	options.SwitchDevice = d.request
	d.options = options
	return d
}

// Startup and later device switches use the same ownership rules.
func (d *desktopDeviceSelection) viewOptions(ctx context.Context, remote bool) desktop.Options {
	options := d.options
	options.BootstrapContext = ctx
	options.KeepServiceOpen = !remote
	if remote {
		options.MessageDrafts = nil
		options.DeviceLinks = d.local
	}
	return options
}

func (d *desktopDeviceSelection) prepare(address string) preparedDeviceView {
	ctx, cancel := context.WithTimeout(d.ctx, 15*time.Second)
	defer cancel()
	var backend contracts.Service = d.local
	if address != "" {
		credentials, ok := d.connections.CredentialsFor(address)
		if !ok {
			return preparedDeviceView{err: errors.New("this device has no saved pairing")}
		}
		var err error
		backend, err = openRemoteBackend(credentials.URL, credentials.Token, credentials.RelayPassword)
		if err != nil {
			return preparedDeviceView{err: err}
		}
	}
	app, err := desktop.NewWithOptions(backend, d.viewOptions(ctx, address != ""))
	if err != nil {
		if address != "" {
			_ = backend.Close()
		}
		return preparedDeviceView{err: err}
	}
	if err := d.connections.SelectDevice(ctx, address); err != nil {
		<-app.RetireDeviceView()
		return preparedDeviceView{err: err}
	}
	return preparedDeviceView{app: app, address: address}
}

func (d *desktopDeviceSelection) request(address string, finish func(error)) {
	if d.window == nil || d.ctx.Err() != nil {
		finish(errors.New("device view is unavailable"))
		return
	}
	window := d.window
	d.workers.Go(func() {
		result := d.prepare(address)
		d.mu.Lock()
		if d.closed {
			d.mu.Unlock()
			if result.app != nil {
				<-result.app.RetireDeviceView()
			}
			return
		}
		d.pending = &result
		d.mu.Unlock()
		window.Update(func() {
			d.mu.Lock()
			current := d.pending
			d.pending = nil
			d.mu.Unlock()
			if current == nil {
				return
			}
			if current.err != nil {
				finish(current.err)
				return
			}
			old := *d.active
			d.retired = slices.DeleteFunc(d.retired, func(done <-chan struct{}) bool {
				select {
				case <-done:
					return true
				default:
					return false
				}
			})
			d.retired = append(d.retired, old.RetireDeviceView())
			d.connections.Activate(current.address)
			*d.active = current.app
			current.app.ReloadDeviceConnections()
			current.app.AttachDeviceView(window)
			d.generation.Set(d.generation.Peek() + 1)
		})
	})
}

func (d *desktopDeviceSelection) View() {
	ui.DynamicOn(d.generation.Get, func(generation uint64) {
		ui.Column().Key("device-view-"+strconv.FormatUint(generation, 10)).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			(*d.active).View()
		})
	})
}

func (d *desktopDeviceSelection) Close() {
	d.cancel()
	d.mu.Lock()
	d.closed = true
	pending := d.pending
	d.pending = nil
	d.mu.Unlock()
	d.workers.Wait()
	if pending != nil && pending.app != nil {
		<-pending.app.RetireDeviceView()
	}
	for _, done := range d.retired {
		<-done
	}
}
