package desktop

import (
	"github.com/egoist/mygo/ui"
)

func (a *App) deviceSettings() {
	revision := a.integrationUI.pageUpdates()
	ui.Dynamic(func() {
		revision.Get()
		a.deviceSettingsContent()
	})
}

func (a *App) deviceSettingsContent() {
	if a.state.Runtime != nil || a.connections != nil {
		for _, device := range a.state.Devices {
			if device.Current {
				a.settingsCard(func() {
					a.settingsDataRow(a.deviceDisplayName(device), devicePlatform(device.Platform), func() {
						controlResourceBadge(tr("Current device"))
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Rename")).OnClick(func() {
							a.integrationUI.RenameID = device.ID
							a.integrationUI.RenameText = device.Name
							a.integrationUI.showRename(true)
						})
					})
				})
			}
		}
	}
	if a.localSharing != nil || a.issuePairingInvitation != nil {
		sectionTitle("Connect your phone to this computer")
		a.settingsCard(func() {
			label := "Remote access is off"
			enabled := a.issuePairingInvitation != nil && (a.localSharing == nil || a.localSharing.Settings().Enabled)
			if enabled {
				label = "Remote access is on"
			}
			a.settingsRow(label, "", func() {
				if enabled {
					primaryButton(tr("Show pairing QR code")).Key("settings-local-pairing").OnClick(a.openLocalPairing)
				} else if a.localSharing != nil {
					primaryButton(tr("Enable remote access")).Key("local-sharing-configure").OnClick(a.editLocalSharing)
				}
			})
		})
	}
	a.runtimeDeviceSettings()
}

func devicePlatform(value string) string {
	switch value {
	case "darwin", "macos":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	case "web":
		return "Web"
	}
	return value
}
