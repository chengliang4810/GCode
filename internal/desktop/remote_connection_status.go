package desktop

import (
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) remoteConnectionStatusVisible() bool {
	return a.runtimeUI.connection.ActiveURL != "" && a.notifications != nil && a.notifications.disconnected
}

func (a *App) remoteConnectionStatus() {
	updates := a.connectionUpdates()
	ui.Show(func() bool {
		updates.Get()
		return a.remoteConnectionStatusVisible()
	}, a.remoteConnectionAlert)
}

func (a *App) remoteConnectionAlert() {
	c := ui.Current()
	ui.Row().Key("remote-connection-status").Style(
		s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.Radius(8), s.BorderWidth(1),
		s.Background(func() s.Color { return s.Palette.Danger.Alpha(.08).Over(c.Theme().Surface) }),
		s.BorderColor(func() s.Color { return s.Palette.Danger.Alpha(.4).Over(c.Theme().Border) }),
	).Role(ui.RoleAlert).Label(tr("Remote connection lost")).
		Children(func() {
			icon("close-circle", 16)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(tr("Remote connection lost")).Style(s.FontSize(design.TextSize(design.TextBase)))
				ui.Text(tr("Reconnecting…")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(s.Palette.TextMuted))
			})
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Device settings")).Style(s.NoShrink(true)).
				OnClick(func() { a.navigate("settings/Devices") })
		})
}
