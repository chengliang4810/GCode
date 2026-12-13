package desktop

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"gcode/internal/pairinvite"
)

type sharingEditor struct {
	input     contracts.LocalSharingInput
	addresses []string
	visible   *ui.Signal[bool]
	loading   *ui.Signal[bool]
	saving    *ui.Signal[bool]
	failure   *ui.Signal[string]
}

func (form *sharingEditor) bind() {
	if form.visible == nil {
		form.visible = ui.NewSignal(false)
		form.loading = ui.NewSignal(false)
		form.saving = ui.NewSignal(false)
		form.failure = ui.NewSignal("")
	}
}

func (a *App) editLocalSharing() {
	form := &a.sharingForm
	form.bind()
	service := a.localSharing
	if service == nil || form.loading.Peek() || form.saving.Peek() {
		return
	}
	form.failure.Set("")
	form.loading.Set(true)
	form.visible.Set(true)
	a.backgroundTask(func() func() {
		settings := service.Settings()
		addresses := pairinvite.LANAddresses("27655")
		return func() {
			form.input = contracts.LocalSharingInput{LocalSharing: settings}
			form.addresses = addresses
			if form.input.DirectAddress == "" && len(addresses) == 1 {
				form.input.DirectAddress = addresses[0]
			}
			form.loading.Set(false)
		}
	})
}

func (a *App) localSharingDialog() {
	form := &a.sharingForm
	if a.localSharing == nil {
		return
	}
	form.bind()
	busy := func() bool { return form.loading.Get() || form.saving.Get() }
	ui.Watch(form.visible.Get, func(open, _ bool) {
		if open {
			return
		}
		if busy() {
			form.visible.Set(true)
			return
		}
		form.input.Password = ""
	})
	a.drawSettingsDialogContent("local-sharing-dialog", func() string { return tr("Remote access on this device") }, form.visible, 540, busy, form.failure.Get, func() {
		ui.Show(func() bool { return !form.loading.Get() }, func() {
			input := &form.input
			relay := ui.NewSignal(input.Relay)
			direct := ui.NewSignal(input.DirectAddress)
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Disabled(form.saving.Get).Children(func() {
				designsystem.Checkbox(&input.Enabled, tr("Allow other devices to connect")).Key("local-sharing-enabled")
				relayInput := designsystem.TextInputSignal(relay).Placeholder("wss://relay.example:27656").
					OnChange(func() { input.Relay = relay.Peek() })
				relayInput.Element.Key("local-sharing-relay").Label(tr("Relay address"))
				ui.DynamicOn(func() bool { return strings.TrimSpace(relay.Get()) != "" }, func(withRelay bool) {
					if withRelay {
						password := designsystem.TextInput(&input.Password).Password(true)
						password.Element.Key("local-sharing-password").Label(tr("Relay password (optional)"))
						designsystem.Checkbox(&input.ClearPassword, tr("Clear saved relay password")).Key("local-sharing-clear-password")
						ui.Text(tr("Leave the password empty to keep it for this relay."))
						return
					}
					ui.Text(tr("With no relay address, devices connect directly over HTTPS."))
					addressInput := designsystem.TextInputSignal(direct).Placeholder("https://192.168.1.20:27655").
						OnChange(func() { input.DirectAddress = direct.Peek() })
					addressInput.Element.Key("local-sharing-direct-address").Label(tr("Reachable HTTPS address"))
					for _, address := range form.addresses {
						textButton(address).Key("local-sharing-address-" + address).OnClick(func() {
							input.DirectAddress = address
							direct.Set(address)
						})
					}
				})
			})
		})
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			textButton(tr("Cancel")).Key("local-sharing-cancel").Disabled(busy).OnClick(func() { form.visible.Set(false) })
			primaryButton(tr("Save")).Key("local-sharing-save").Disabled(busy).OnClick(a.saveLocalSharing)
		})
	})
}

func (a *App) saveLocalSharing() {
	form := &a.sharingForm
	form.bind()
	if a.localSharing == nil || form.loading.Peek() || form.saving.Peek() {
		return
	}
	form.saving.Set(true)
	form.failure.Set("")
	input, service := form.input, a.localSharing
	a.backgroundTask(func() func() {
		err := service.Configure(input)
		return func() {
			form.saving.Set(false)
			if err != nil {
				form.failure.Set(err.Error())
				return
			}
			form.input = contracts.LocalSharingInput{}
			form.addresses = nil
			form.visible.Set(false)
			a.sidebarUI.pairingVersion++
			a.sidebarUI.invitation().Set(invitationView{})
			a.sidebarUI.pairingVisibility().Set(input.Enabled)
			if input.Enabled {
				a.refreshLocalInvitation()
			}
		}
	})
}
