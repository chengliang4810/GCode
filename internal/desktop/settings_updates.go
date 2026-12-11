package desktop

import (
	"gcode/internal/appinfo"
)

func (a *App) aboutVersion() {
	a.settingsCard(func() {
		a.settingsRowWithText("about-version", tr("Current version"), appinfo.Version, func() {
			if a.checkForUpdates != nil {
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Check for updates…")).OnClick(a.checkForUpdates)
			}
		})
	})
}
