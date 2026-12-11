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
	t := c.Theme()
	// TODO(mygo 1.0): .Background(s.Palette.Danger.Alpha(.08).Over(t.Surface)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.Palette.Danger.Alpha(.4).Over(t.Border)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key("remote-connection-status").Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.Radius(8), s.Background(s.Palette.
		Danger.Alpha(.08).Over(t.Surface)), s.BorderWidth(1), s.BorderColor(s.Palette.
		Danger.Alpha(.4).Over(t.Border))).Role(ui.RoleAlert).Label(tr("Remote connection lost")).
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
