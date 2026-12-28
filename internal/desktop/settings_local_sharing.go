package desktop

import (
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
)

type sharingStatus struct {
	enabled bool
	pending bool
	failure string
}

type sharingEditor struct {
	status          *ui.Signal[sharingStatus]
	returnToPairing bool
	input           contracts.LocalSharingInput

	grants  []contracts.DeviceGrant
	visible *ui.Signal[bool]
	loading *ui.Signal[bool]
	saving  *ui.Signal[bool]
	failure *ui.Signal[string]
}

func (form *sharingEditor) bind() {
	if form.visible == nil {
		form.visible = ui.NewSignal(false)
		form.loading = ui.NewSignal(false)
		form.saving = ui.NewSignal(false)
		form.failure = ui.NewSignal("")
	}
}

func (a *App) sharingStatus() *ui.Signal[sharingStatus] {
	form := &a.sharingForm
	if form.status == nil {
		enabled := a.issuePairingInvitation != nil
		if a.localSharing != nil {
			enabled = a.localSharing.Settings().Enabled
		}
		form.status = ui.NewSignal(sharingStatus{enabled: enabled})
	}
	return form.status
}

func (a *App) toggleSharing(enabled bool) {
	form := &a.sharingForm
	form.bind()
	state := a.sharingStatus()
	before := state.Peek()
	service := a.localSharing
	if service == nil || before.pending || form.loading.Peek() || form.saving.Peek() {
		return
	}
	state.Set(sharingStatus{enabled: enabled, pending: true})
	a.sidebarUI.pairingVersion++
	a.sidebarUI.invitation().Set(invitationView{})
	a.backgroundTask(func() func() {
		settings := service.Settings()
		settings.Enabled = enabled
		err := service.Configure(contracts.LocalSharingInput{LocalSharing: settings})
		return func() {
			if err != nil {
				state.Set(sharingStatus{enabled: before.enabled, failure: tr(err.Error())})
				return
			}
			state.Set(sharingStatus{enabled: enabled})
			if enabled {
				a.openLocalPairing()
			}
		}
	})
}

func (a *App) editLocalSharing() {
	form := &a.sharingForm
	form.bind()
	service := a.localSharing
	if service == nil || form.loading.Peek() || form.saving.Peek() {
		return
	}
	form.returnToPairing = a.sidebarUI.pairingVisibility().Peek()
	a.sidebarUI.pairingVisibility().Set(false)
	form.failure.Set("")
	form.loading.Set(true)
	form.visible.Set(true)
	a.backgroundTask(func() func() {
		settings := service.Settings()
		grants, err := service.DeviceGrants()

		return func() {
			form.input = contracts.LocalSharingInput{LocalSharing: settings}

			form.grants = grants
			if err != nil {
				form.failure.Set(err.Error())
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
		if form.returnToPairing {
			form.returnToPairing = false
			a.sidebarUI.pairingVisibility().Set(true)
		}
	})
	a.drawSettingsDialogContent("local-sharing-dialog", func() string { return tr("Remote access on this device") }, form.visible, 540, busy, form.failure.Get, func() {
		ui.Show(func() bool { return !form.loading.Get() }, func() {
			input := &form.input
			relay := ui.NewSignal(input.Relay)
			direct := ui.NewSignal(input.DirectAddress)
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Disabled(form.saving.Get).Children(func() {
				for index := range form.grants {
					grant := &form.grants[index]
					sectionTitle(grant.Name + " (" + grant.ID + ")")
					a.settingsCard(func() {
						if runtime.GOOS == "windows" {
							a.settingsRow("Remote desktop", "", func() {
								a.controlSwitch(&grant.Screen, tr("Remote desktop"), false, nil).Key("screen-grant-" + grant.ID)
							})
						}
						a.settingsRow("Terminal", "", func() { a.controlSwitch(&grant.Terminal, tr("Terminal"), false, nil).Key("terminal-grant-" + grant.ID) })
						designsystem.Checkbox(&grant.Remove, tr("Remove device on save")).Key("remove-device-" + grant.ID)
					})
				}
				sectionTitle("Relay address")
				relayInput := designsystem.TextInputSignal(relay).Placeholder("wss://relay.yixi.top").
					OnChange(func() { input.Relay = relay.Peek() })
				relayInput.Element.Key("local-sharing-relay").Label(tr("Relay address"))
				ui.DynamicOn(func() bool { return strings.TrimSpace(relay.Get()) != "" }, func(withRelay bool) {
					if withRelay {
						password := designsystem.TextInput(&input.Password).Password(true)
						password.Element.Key("local-sharing-password").Label(tr("Relay password (optional)"))
						designsystem.Checkbox(&input.ClearPassword, tr("Clear saved relay password")).Key("local-sharing-clear-password")
						ui.Text(tr("Leave the password empty to keep it for this relay."))

					} else {
						ui.Text(tr("With no relay address, devices connect directly over HTTPS."))
					}
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					sectionTitle("Reachable HTTPS address")
					addressInput := designsystem.TextInputSignal(direct).Placeholder(tr("Detect automatically")).
						OnChange(func() { input.DirectAddress = direct.Peek() })
					addressInput.Element.Key("local-sharing-direct-address").Label(tr("Reachable HTTPS address"))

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
	if form.grants != nil {
		var ids, screens []string
		for _, grant := range form.grants {
			if grant.Remove {
				input.Revoke = append(input.Revoke, grant.ID)
				continue
			}
			if grant.Screen {
				screens = append(screens, grant.ID)
			}
			if grant.Terminal {
				ids = append(ids, grant.ID)
			}
		}
		input.ScreenDevices = strings.Join(screens, " ")
		input.TerminalDevices = strings.Join(ids, " ")
	}
	a.backgroundTask(func() func() {
		err := service.Configure(input)
		return func() {
			form.saving.Set(false)
			if err != nil {
				form.failure.Set(err.Error())
				return
			}
			form.returnToPairing = false
			a.sharingStatus().Set(sharingStatus{enabled: input.Enabled})
			form.input = contracts.LocalSharingInput{}

			form.visible.Set(false)
			a.sidebarUI.pairingVersion++
			a.sidebarUI.invitation().Set(invitationView{})
			a.sidebarUI.pairingVisibility().Set(true)
			if input.Enabled {
				a.refreshLocalInvitation()
			}
		}
	})
}
