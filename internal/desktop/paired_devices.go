package desktop

import (
	"fmt"
	"runtime"
	"slices"

	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pairedDeviceList struct {
	items            *ui.Signal[[]contracts.DeviceGrant]
	failure          *ui.Signal[string]
	removeFailure    *ui.Signal[string]
	busy, confirming *ui.Signal[bool]
	selected         contracts.DeviceGrant
	reload           uint64
	reset            *ui.Signal[int]
}

func (d *pairedDeviceList) bind() {
	d.items = ui.NewSignalFunc([]contracts.DeviceGrant(nil), slices.Equal)
	d.failure = ui.NewSignal("")
	d.removeFailure = ui.NewSignal("")
	d.busy = ui.NewSignal(false)
	d.confirming = ui.NewSignal(false)
	d.reset = ui.NewSignal(0)
}

func (a *App) watchPairedDevices() {
	if a.localSharing == nil {
		return
	}
	window, changes := a.win, a.localSharing.DeviceChanges()
	go func() {
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-changes:
				window.Update(func() {
					if !a.closed {
						a.refreshPairedDevices()
					}
				})
			}
		}
	}()
}

func (a *App) refreshPairedDevices() {
	d, service := &a.sharingForm.devices, a.localSharing
	d.reload++
	version := d.reload
	a.backgroundTask(func() func() {
		grants, err := service.DeviceGrants()
		return func() {
			if d.reload != version {
				return
			}
			if err != nil {
				d.failure.Set(tr(err.Error()))
				return
			}
			d.failure.Set("")
			if !slices.EqualFunc(grants, d.items.Peek(), func(a, b contracts.DeviceGrant) bool { return a.ID == b.ID }) {
				a.hidePairingCode()
			}
			d.items.Set(grants)
		}
	})
}

func (a *App) changePairedDevice(change func() error, finish func(error)) {
	d := &a.sharingForm.devices
	if d.busy.Peek() {
		return
	}
	d.busy.Set(true)
	a.backgroundTask(func() func() {
		err := change()
		return func() {
			d.busy.Set(false)
			finish(err)
			a.refreshPairedDevices()
		}
	})
}

func (a *App) pairedDevices(prefix string) {
	if a.localSharing == nil {
		return
	}
	d := &a.sharingForm.devices
	sectionTitle("Devices paired with this computer")
	a.settingsCard(func() {
		ui.Show(func() bool { return d.failure.Get() != "" }, func() {
			inlineError(a.palette, prefix+"paired-devices-error", d.failure.Get, 72)
		})
		ui.Show(func() bool { return len(d.items.Get()) == 0 && d.failure.Get() == "" }, func() {
			settingsRowLayout(prefix + "paired-devices-empty").Role(ui.RoleStatus).Label(tr("No paired devices")).Children(func() {
				ui.Text(tr("No paired devices"))
			})
		})
		ui.DynamicOn(d.reset.Get, func(_ int) {
			ui.For(d.items.Get, func(device contracts.DeviceGrant) string { return device.ID }, func(device contracts.DeviceGrant) {
				ui.Show(func() bool {
					items := d.items.Get()
					return len(items) > 0 && items[0].ID != device.ID
				}, line)
				settingsRowLayout(prefix + "paired-device-" + device.ID).
					Style(s.Wrap(true)).Disabled(d.busy.Get).Children(func() {
					a.controlPairedDevice(prefix+"device-status-"+device.ID, device.Name, device.ID, device.Online)
					if device.CanControl {
						if runtime.GOOS == "windows" {
							a.devicePermission(prefix+"screen-grant-", "Remote desktop", "Allow screen control and browser access", device, device.Screen, a.localSharing.SetScreenEnabled)
						}
						a.devicePermission(prefix+"terminal-grant-", "Terminal", "Allow shell commands on this computer", device, device.Terminal, a.localSharing.SetTerminalEnabled)
					} else {
						controlResourceBadge(tr("Read only"))
					}
					iconButton("trash-bin-minimalistic", tr("Delete device")+" "+device.Name).Key(prefix + "remove-device-" + device.ID).OnClick(func() {
						d.selected = device
						d.removeFailure.Set("")
						d.confirming.Set(true)
					})
				})
			})
		})
	})
}

func (a *App) devicePermission(key, title, hint string, device contracts.DeviceGrant, current bool, set func(string, bool) error) {
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.Text(tr(title))
		a.controlSwitch(&current, tr(title)+" "+device.Name, false, func(enabled bool) {
			a.changePairedDevice(func() error { return set(device.ID, enabled) }, func(err error) {
				if err != nil {
					d := &a.sharingForm.devices
					d.reset.Set(d.reset.Peek() + 1)
					a.notification(toastError, tr(err.Error()))
				}
			})
		}).Key(key + device.ID).Tooltip(tr(hint))
	})
}

func (a *App) removePairedDeviceDialog() {
	if a.localSharing == nil {
		return
	}
	d := &a.sharingForm.devices
	a.drawSettingsDialogContent("remove-paired-device-dialog", func() string { return tr("Delete device") }, d.confirming, 440, d.busy.Get, d.removeFailure.Get, func() {
		device := d.selected
		ui.Text(fmt.Sprintf(tr("Delete “%s” (%s)?"), device.Name, device.ID)).Style(s.Width(s.Fill))
		ui.Text(tr("This disconnects the device immediately. To reconnect, scan a new pairing code.")).Style(s.Width(s.Fill))
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			textButton(tr("Cancel")).Key("remove-paired-device-cancel").OnClick(func() { d.confirming.Set(false) })
			dangerButton(tr("Confirm delete")).Key("remove-paired-device-confirm").OnClick(func() {
				id, service := d.selected.ID, a.localSharing
				a.changePairedDevice(func() error { return service.RemoveDevice(id) }, func(err error) {
					if err != nil {
						d.removeFailure.Set(tr("Could not save the removal. Check disk space and permissions, then retry before restarting."))
						return
					}
					d.confirming.Set(false)
				})
			})
		})
	})
}
