package desktop

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"gcode/internal/appusage"
	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type menuBarState struct {
	Tray       *mygo.Tray
	Window     *mygo.Window
	tab        *ui.Signal[string]
	Error      string
	Title      string
	UsageDay   string
	UsageDirty bool
}

func (s *menuBarState) selection() *ui.Signal[string] {
	if s.tab == nil {
		s.tab = ui.NewSignal("")
	}
	return s.tab
}

func (a *App) syncMenuBar() {
	if a.win == nil || a.closed {
		return
	}
	s := &a.menuBar
	if !a.state.Settings.MenuBar {
		a.closeMenuBar()
		return
	}
	if s.Tray == nil {
		png, err := assets.MenuBarIcon()
		if err == nil {
			s.Tray, err = mygo.NewTray(mygo.TrayOptions{ID: "gcode-task-usage", Icon: png, IconIsTemplate: true, ToolTip: a.t("Tasks and usage")})
		}
		if err != nil {
			s.Error = err.Error()
			return
		}
		s.Error = ""
		s.Tray.OnClick(a.openMenuPanel)
		s.Tray.OnRightClick(a.openMenuPanel)
		a.syncMenuBarTitle()
		a.refreshMenuBarUsage()
	}
	a.syncMenuBarTitle()
	if s.Window != nil {
		// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
		s.Window.Invalidate()
	}
}

func (a *App) closeMenuBar() {
	s := &a.menuBar
	if s.Window != nil {
		window := s.Window
		s.Window = nil
		window.Close()
	}
	if s.Tray != nil {
		s.Tray.Destroy()
		s.Tray = nil
	}
	s.Title = ""
	s.UsageDay = ""
}

func (a *App) openMenuPanel() {
	s := &a.menuBar
	if s.Tray == nil {
		return
	}
	if s.Window == nil {
		spec := design.MenuPanel()
		window := mygo.NewFlyout(mygo.FlyoutOptions{
			Tray: s.Tray, Placement: mygo.PlacementBottomEnd, Gap: 6, Width: spec.Width, Height: spec.Height,
			Hidden: true, Focusable: true, Shadow: true, CornerRadius: spec.Radius,
			Vibrancy: mygo.VibrancyPopover, Content: ui.View(a.menuPanelView),
		})
		s.Window = window
		window.SetTitle("GCode: " + a.t("Tasks and usage"))
		window.OnClose(func(event *mygo.CloseEvent) {
			if !a.closed && s.Window == window {
				event.PreventDefault()
				window.Hide()
			}
		})
	}
	if s.Window.IsVisible() {
		s.Window.Hide()
		return
	}
	a.refreshAppUsage()
	s.Window.Show()
}

func (a *App) menuPanelNavigate(route string) {
	if a.menuBar.Window != nil {
		a.menuBar.Window.Hide()
	}
	if a.win == nil {
		if route != "" {
			a.navigate(route)
		}
		return
	}
	a.win.Update(func() {
		if a.closed {
			return
		}
		if route != "" {
			a.navigate(route)
		}
		a.win.Show()
		a.win.Focus()
	})
}

func menuPanelTasks(snapshot contracts.Snapshot, active bool) []contracts.Session {
	tasks := []contracts.Session{}
	for _, session := range snapshot.Sessions {
		if session.Archived || session.SubagentType != "" {
			continue
		}
		running := session.Status == contracts.Working || session.Status == contracts.AwaitingInput
		if active && running || !active && session.Unread && !running {
			tasks = append(tasks, session)
		}
	}
	slices.SortFunc(tasks, func(a, b contracts.Session) int {
		if n := b.UpdatedAt.Compare(a.UpdatedAt); n != 0 {
			return n
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return tasks
}

func (a *App) menuPanelView() {
	c := ui.Current()
	c.SetTheme(a.palette.UI())
	spec := design.MenuPanel()
	selection := a.menuBar.selection()

	background := style.Palette.Background
	// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if c.Vibrancy().Get() {
		background = design.Glass(a.palette, "frosted", true)
	}
	c.Root().Style(style.Background(style.Transparent))
	now := time.Now()
	unread := menuPanelTasks(a.state, false)
	active := menuPanelTasks(a.state, true)
	today := a.appUsage.report.Days[now.Format("2006-01-02")]
	var trend [30]int64
	var total int64
	for i := range trend {
		day := now.AddDate(0, 0, i-29)
		trend[i] = a.appUsage.report.Days[day.Format("2006-01-02")].Tokens
		total += trend[i]
	}
	// TODO(mygo 1.0): .Padding(spec.Padding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(spec.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("menubar-panel").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(spec.Padding), style.Gap(spec.Gap), style.Background(background)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text("GCode").Style(style.FontWeight(style.Bold), style.FontSize(18))
			ui.Text(a.menuPanelUpdated()).Style(style.Grow(1), style.TextColor(style.Palette.TextMuted))
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("refresh", tr("Refresh")).Disabled(a.appUsage.loading).OnClick(a.refreshAppUsage)
		})
		ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			// TODO(mygo 1.0): .FontSize(design.TextSize(spec.Heading)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Your work, at a glance")).Style(style.FontSize(design.TextSize(spec.Heading)), style.FontWeight(style.Bold))
			ui.Textf(tr("%d active, %d unread"), len(active), len(unread)).Style(style.TextColor(style.Palette.TextMuted), style.FontFeatures("tnum"))
		})
		ui.Row().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			for _, tab := range []struct{ key, label string }{{"", "Unread"}, {"active", "In progress"}, {"today", "Usage today"}} {
				tab := tab
				// TODO(mygo 1.0): controlNavButton no longer takes a context: give the key to the element it makes with .Key
				controlNavButton(tr(tab.label), func() bool { return selection.Get() == tab.key }).Style(style.Grow(1)).Children(func() { ui.Text(tr(tab.label)) }).OnClick(func() { selection.Set(tab.key) })
			}
		})
		ui.ScrollView().Key("menubar-content").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			ui.DynamicOn(selection.Get, func(tab string) {
				if tab == "today" {
					if a.appUsage.errorText != "" {
						// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(a.appUsage.errorText).Style(style.TextColor(a.palette.Readable(a.palette.Danger)))
						return
					}
					if a.appUsage.generated.IsZero() {
						ui.Text(tr("Loading usage…")).Style(style.TextColor(style.Palette.TextMuted))
						return
					}
					// TODO(mygo 1.0): .FontSize(design.TextSize(spec.Metric)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(compactUsage(today.Tokens)).Style(style.FontSize(design.TextSize(spec.Metric)), style.FontWeight(style.Bold), style.FontFeatures("tnum"))
					ui.Text(tr("Token today")).Style(style.TextColor(style.Palette.TextMuted))
					ui.Textf(tr("%d turns, %d tools"), today.Turns, today.Tools).Style(style.TextColor(style.Palette.TextMuted), style.FontFeatures("tnum"))
					for _, model := range appusage.Models([]appusage.Day{today}) {
						ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
							ui.Text(a.usageModelName(model.ID)).Style(style.Grow(1), style.SingleLine(true))
							ui.Text(compactUsage(model.Tokens)).Style(style.FontFeatures("tnum"))
						})
					}
					return
				}
				tasks := unread
				empty := "No unread results"
				if tab == "active" {
					tasks = active
					empty = "No tasks in progress"
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(tasks) == 0 {
					ui.Text(tr(empty)).Style(style.TextColor(style.Palette.TextMuted), style.Margin(0, 8))
				}
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, value := range tasks {
					session := value
					// TODO(mygo 1.0): controlTileButton no longer takes a context: give the key to the element it makes with .Key
					controlTileButton(false).Style(style.Width(style.Fill)).Label(session.Title).OnClick(func() { a.menuPanelNavigate("chat/" + session.ID) }).Children(func() {
						ui.Column().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
							ui.Text(session.Title).Style(style.FontWeight(style.Bold), style.SingleLine(true))
							// The outcome keeps naming a failure the user has already
							// seen, which the core settles back to idle.
							label := "Completed"
							switch {
							case session.Status == contracts.Working:
								label = "Working"
							case session.Status == contracts.AwaitingInput:
								label = "Waiting for input"
							case session.LastOutcome == "failed":
								label = "Failed"
							}
							ui.Text(tr(label)).Style(style.TextColor(style.Palette.TextMuted))
						})
					})
				}
			})
		})
		// TODO(mygo 1.0): controlTileButton no longer takes a context: give the key to the element it makes with .Key
		controlTileButton(false).Style(style.Width(style.Fill)).Label(tr("Open usage statistics")).OnClick(func() { a.menuPanelNavigate("settings/Usage statistics") }).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Gap(5)).Children(func() {
					ui.Text(tr("Last 30 days on this host")).Style(style.TextColor(style.Palette.TextMuted))
					value := "—"
					if !a.appUsage.generated.IsZero() && a.appUsage.errorText == "" {
						value = compactUsage(total)
					}
					ui.Text(value+" "+tr("Tokens")).Style(style.FontWeight(style.Bold), style.FontFeatures("tnum"))
				})
				menuUsageTrend(trend, style.Palette.Accent)
				icon("alt-arrow-right", 14)
			})
		})
		ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
			buttonWithIcon(tr("Open GCode"), "action-play", designsystem.ButtonSecondary).Style(style.Grow(1)).OnClick(func() { a.menuPanelNavigate("") })
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("settings", tr("Menu bar settings")).OnClick(func() { a.menuPanelNavigate("settings/Usage statistics") })
		})
	})
}

func (a *App) menuPanelUpdated() string {
	if a.appUsage.loading {
		return tr("Refreshing…")
	}
	if a.appUsage.errorText != "" {
		return tr("Refresh failed")
	}
	if a.appUsage.generated.IsZero() {
		return tr("Not refreshed")
	}
	return fmt.Sprintf(tr("Updated at %s"), i18n.Date(a.state.Settings.General.Language, a.appUsage.generated.Local(), "15:04"))
}

func menuUsageTrend(values [30]int64, color style.Color) {
	ui.Box().Key("menubar-usage-trend").Style(style.Width(80), style.Height(32)).Label(tr("30-day Token trend")).Draw(func(p *ui.Painter, r ui.Rect) {
		var peak int64
		for _, value := range values {
			peak = max(peak, value)
		}
		points := make([][2]float32, len(values))
		for i, value := range values {
			points[i] = [2]float32{r.X + float32(i)*r.W/29, r.Y + r.H - 2 - float32(value)/float32(max(1, peak))*(r.H-4)}
		}
		p.StrokePolyline(points, 1.5, color)
	})
}

// The menu bar is useful without opening its panel. Only committed usage events
// and a calendar rollover refresh this reading; streamed text does not poll it.
func (a *App) menuBarUsageTitle(now time.Time) string {
	if a.appUsage.generated.IsZero() || a.appUsage.errorText != "" {
		return "—"
	}
	return compactUsage(a.appUsage.report.Days[now.Format("2006-01-02")].Tokens) + " " + a.t("Tokens")
}

func (a *App) syncMenuBarTitle() {
	s := &a.menuBar
	if s.Tray == nil {
		return
	}
	title := a.menuBarUsageTitle(time.Now())
	if title != s.Title {
		s.Title = title
		s.Tray.SetTitle(title)
	}
}

func (a *App) refreshMenuBarDay() {
	s := &a.menuBar
	if s.Tray != nil && !a.appUsage.loading && s.UsageDay != time.Now().Format("2006-01-02") {
		a.refreshAppUsage()
	}
}

func (a *App) refreshMenuBarUsage() {
	if a.menuBar.Tray == nil {
		return
	}
	if a.appUsage.loading {
		a.menuBar.UsageDirty = true
		return
	}
	a.menuBar.UsageDirty = false
	a.refreshAppUsage()
}

func (a *App) menuBarSettings() {
	a.settingsCard(func() {
		a.settingsRow("Show tasks and usage in menu bar", "Unread results, active tasks and Token usage.", func() {
			ui.Row().Style(style.Gap(8)).Children(func() {
				// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
				iconButton("widget", tr("Open menu bar panel")).Disabled(!a.state.Settings.MenuBar).OnClick(a.openMenuPanel)
				// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
				a.controlSwitch(&a.state.Settings.MenuBar, tr("Toggle ")+tr("Show tasks and usage in menu bar"), false, func(bool) { a.syncMenuBar(); a.saveSettings() })
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.menuBar.Error != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(a.menuBar.Error).Style(style.TextColor(a.palette.Readable(a.palette.Danger)))
		}
	})
}
