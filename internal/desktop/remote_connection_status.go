package desktop

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func (a *App) remoteConnectionStatusVisible() bool {
	return a.runtimeUI.connection.ActiveURL != "" && a.notifications != nil && a.notifications.disconnected
}

func (a *App) remoteConnectionStatus(c *ui.Context) {
	if !a.remoteConnectionStatusVisible() {
		return
	}
	t := c.Theme()
	ui.Row(c.Key("remote-connection-status")).FillWidth().
		Role(ui.RoleAlert).Label(tr(c, "Remote connection lost")).
		Padding(8, 12).Gap(8).AlignItems(ui.Center).
		Radius(8).Background(t.Danger.Alpha(.08).Over(t.Surface)).
		Border(1, t.Danger.Alpha(.4).Over(t.Border)).Children(func() {
		icon(c, "close-circle", 16)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, tr(c, "Remote connection lost")).FontSize(design.TextSize(c, design.TextBase)).Wrap()
			ui.Text(c, tr(c, "Reconnecting…")).FontSize(design.TextSize(c, design.TextSmall)).TextColor(t.TextMuted).Wrap()
		})
		textButton(c.Key("remote-connection-settings"), tr(c, "Device settings")).Shrink(0).
			OnClick(func() { a.navigate("settings/Devices") })
	})
}
