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
	input      contracts.LocalSharingInput
	addresses  []string
	open, busy bool
	err        string
}

func (a *App) editLocalSharing() {
	form := &a.sharingForm
	service := a.localSharing
	if service == nil || form.busy {
		return
	}
	*form = sharingEditor{open: true, busy: true}
	a.backgroundTask(func() func() {
		settings := service.Settings()
		addresses := pairinvite.LANAddresses("27655")
		return func() {
			form.busy = false
			form.input.LocalSharing = settings
			form.addresses = addresses
			if form.input.DirectAddress == "" && len(addresses) == 1 {
				form.input.DirectAddress = addresses[0]
			}
		}
	})
}

func (a *App) localSharingDialog() {
	c := ui.Current()
	form := &a.sharingForm
	if a.localSharing == nil || !form.open {
		return
	}
	input := &form.input
	a.settingsEditorDialog("local-sharing-dialog", "Remote access on this device", &form.open, form.busy, 540, form.err, func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.Checkbox(c.Key("local-sharing-enabled"), &input.Enabled, tr("Allow other devices to connect"))
		designsystem.TextInput(c.Key("local-sharing-relay"), &input.Relay).
			Label(tr("Relay address")).Placeholder("wss://relay.example:27656")
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if strings.TrimSpace(input.Relay) != "" {
			designsystem.TextInput(c.Key("local-sharing-password"), &input.Password).Password().
				Label(tr("Relay password (optional)"))
			designsystem.Checkbox(c.Key("local-sharing-clear-password"), &input.ClearPassword, tr("Clear saved relay password"))
			ui.Text(tr("Leave the password empty to keep it for this relay."))
			return
		}
		ui.Text(tr("With no relay address, devices connect directly over HTTPS."))
		designsystem.TextInput(c.Key("local-sharing-direct-address"), &input.DirectAddress).
			Label(tr("Reachable HTTPS address")).Placeholder("https://192.168.1.20:27655")
		for _, address := range form.addresses {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(address).OnClick(func() { input.DirectAddress = address })
		}
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).OnClick(func() { *form = sharingEditor{} })
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Save")).OnClick(a.saveLocalSharing)
		})
	})
}

func (a *App) saveLocalSharing() {
	form := &a.sharingForm
	if form.busy {
		return
	}
	form.busy, form.err = true, ""
	input, service := form.input, a.localSharing
	a.backgroundTask(func() func() {
		err := service.Configure(input)
		return func() {
			form.busy = false
			if err != nil {
				form.err = err.Error()
				return
			}
			*form = sharingEditor{}
			a.sidebarUI.pairingVersion++
			a.sidebarUI.pairing = invitationView{}
			a.sidebarUI.mobileOpen = input.Enabled
			if input.Enabled {
				a.refreshLocalInvitation()
			}
		}
	})
}
