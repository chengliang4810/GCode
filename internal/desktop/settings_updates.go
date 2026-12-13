package desktop

import (
	"gcode/internal/appinfo"
)

func (a *App) aboutVersion() {
	a.settingsCard(func() {
		a.settingsRowWithText("about-version", tr("Current version"), appinfo.Version, func() {
			if a.checkForUpdates != nil {
				textButton(tr("Check for updates…")).Key("check-for-updates").OnClick(a.checkForUpdates)
			}
		})
	})
}
