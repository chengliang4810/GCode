package desktop

import (
	"strings"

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

func (a *App) localSharingDialog(c *ui.Context) {
	form := &a.sharingForm
	if a.localSharing == nil || !form.open {
		return
	}
	input := &form.input
	a.settingsEditorDialog(c, "local-sharing-dialog", "Remote access on this device", &form.open, form.busy, 540, form.err, func() {
		designsystem.Checkbox(c.Key("local-sharing-enabled"), &input.Enabled, tr(c, "Allow other devices to connect"))
		designsystem.TextInput(c.Key("local-sharing-relay"), &input.Relay).
			Label(tr(c, "Relay address")).Placeholder("wss://relay.example:27656")
		if strings.TrimSpace(input.Relay) != "" {
			designsystem.TextInput(c.Key("local-sharing-password"), &input.Password).Password().
				Label(tr(c, "Relay password (optional)"))
			designsystem.Checkbox(c.Key("local-sharing-clear-password"), &input.ClearPassword, tr(c, "Clear saved relay password"))
			ui.Text(c, tr(c, "Leave the password empty to keep it for this relay.")).Wrap()
			return
		}
		ui.Text(c, tr(c, "With no relay address, devices connect directly over HTTPS.")).Wrap()
		designsystem.TextInput(c.Key("local-sharing-direct-address"), &input.DirectAddress).
			Label(tr(c, "Reachable HTTPS address")).Placeholder("https://192.168.1.20:27655")
		for _, address := range form.addresses {
			textButton(c.Key("local-sharing-address-"+address), address).OnClick(func() { input.DirectAddress = address })
		}
	}, func() {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("local-sharing-cancel"), tr(c, "Cancel")).OnClick(func() { *form = sharingEditor{} })
			primaryButton(c.Key("local-sharing-save"), tr(c, "Save")).OnClick(a.saveLocalSharing)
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
