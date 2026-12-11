package desktop

import (
	"gcode/internal/i18n"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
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
					// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
					primaryButton(tr("Show pairing QR code")).OnClick(a.openLocalPairing)
				} else if a.localSharing != nil {
					// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
					primaryButton(tr("Enable remote access")).OnClick(a.editLocalSharing)
				}
			})
		})
	}
	if a.state.Runtime != nil || a.connections != nil {
		a.runtimeDeviceSettings()
		return
	}
	copy := "Devices in this workspace."
	scope := a.state.Integrations.WorkspaceScope
	switch scope {
	case "local":
		copy = "Devices in this local workspace."
	case "synced":
		copy = "Devices synced to this workspace."
	}
	a.integrationSubtitle(copy)
	for _, current := range []bool{true, false} {
		if !current && scope == "local" {
			continue
		}
		devices := []contracts.Device{}
		for _, d := range a.state.Devices {
			if d.Current == current {
				devices = append(devices, d)
			}
		}
		if current && len(devices) == 0 {
			continue
		}
		label := "Other devices"
		if current {
			label = "This device"
		}
		sectionTitle(label)
		a.settingsCard(func() {
			if len(devices) == 0 {
				a.settingsRow("Sign in on another device to see it here.", "", func() {})
			}
			for i, d := range devices {
				if i > 0 {
					line()
				}
				a.deviceRow(d)
			}
		})
	}
}

func (a *App) deviceRow(d contracts.Device) {
	c := ui.Current()
	meta := devicePlatform(d.Platform)
	presence := "Offline"
	switch d.Status {
	case "asleep":
		presence = "Asleep"
	case "connected":
		presence = "Online"
	}
	if d.Version != "" {
		meta += ", v" + d.Version
	}
	if !d.Current && d.Platform == "cloud" {
		meta += ", " + tr(presence)
	} else if !d.Current && presence == "Online" {
		meta += ", " + tr("Online")
	} else if !d.Current {
		meta += ", " + i18n.In(a.state.Settings.General.Language, "Last seen %s", deviceLastSeen(d.LastSeen, a.state.Integrations.ObservedAt, a.state.Settings.General.Language))
	}
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	services := c
	a.settingsDataRow(a.deviceDisplayName(d), meta, func() {
		copied := ui.NewSignal(false)
		var cancel func()
		ui.OnCleanup(func() {
			if cancel != nil {
				cancel()
			}
		})
		designsystem.Button("", designsystem.ButtonPlain).Label(tr("Copy device ID ") + d.ID).Tooltip(d.ID).OnClick(func() {
			services.WriteClipboard(d.ID)
			copied.Set(true)
			if cancel != nil {
				cancel()
			}
			cancel = c.After(1800*time.Millisecond, func() { copied.Set(false) })
		}).Children(func() {
			ui.Text(func() string {
				if copied.Get() {
					return tr("Copied")
				}
				return tr("Copy ID")
			})
		})
		textButton(tr("Rename")).Label(tr("Rename ") + d.Name).OnClick(func() {
			a.integrationUI.RenameID = d.ID
			a.integrationUI.RenameText = d.Name
			a.integrationUI.showRename(true)
		})
	})
}

func devicePlatform(value string) string {
	switch value {
	case "darwin", "macos":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	case "cloud":
		return "Cloud"
	case "web":
		return "Web"
	}
	return value
}
func deviceLastSeen(at, now time.Time, language ...string) string {
	lang := "en"
	if len(language) > 0 {
		lang = language[0]
	}
	if at.IsZero() {
		return i18n.In(lang, "never seen")
	}
	seconds := int64(now.Sub(at).Seconds())
	switch {
	case seconds < 60:
		return i18n.In(lang, "just now")
	case seconds < 3600:
		return i18n.In(lang, "%dm ago", seconds/60)
	case seconds < 86400:
		return i18n.In(lang, "%dh ago", seconds/3600)
	default:
		return i18n.In(lang, "%dd ago", seconds/86400)
	}
}
