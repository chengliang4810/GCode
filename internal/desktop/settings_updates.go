package desktop

import (
	"gcode/internal/appinfo"
	"github.com/egoist/mygo/ui"
)

func (a *App) aboutVersion(c *ui.Context) {
	a.settingsCard(c, func() {
		a.settingsRowWithText(c, "about-version", tr(c, "Current version"), appinfo.Version, func() {
			if a.checkForUpdates != nil {
				textButton(c.Key("check-for-updates"), tr(c, "Check for updates…")).OnClick(a.checkForUpdates)
			}
		})
	})
}
