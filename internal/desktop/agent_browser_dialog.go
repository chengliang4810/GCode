package desktop

import (
	"gcode/internal/browser"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) agentBrowserDialog() {
	if _, ok := a.service.(browser.Manager); !ok {
		return
	}
	d := &a.agentBrowser
	if d.open == nil {
		d.open = ui.NewSignal(false)
		d.status = ui.NewSignal(browser.EngineStatus{})
		d.activity = ui.NewSignal(browserIdle)
		d.installing = ui.NewSignal(false)
		d.failure = ui.NewSignal("")
	}
	a.watchAgentBrowser()
	a.drawSettingsDialogContent("agent-browser-dialog", func() string { return tr("Agent browser") },
		d.open, 560, func() bool { return false }, d.failure.Get, func() {
			var actions ui.Element
			prepareChrome := ui.NewSignal(false)
			ui.Watch(func() browser.Engine { return d.status.Get().Selected }, func(_, _ browser.Engine) {
				prepareChrome.Set(false)
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				a.agentBrowserChoices(func(engine browser.Engine) {
					prepareChrome.Set(engine == browser.Chrome)
					if engine == browser.Chrome {
						actions.ScrollIntoView(ui.ScrollIntoViewOptions{})
						return
					}
					a.selectAgentBrowser(engine)
				})
			})
			line()
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(a.agentBrowserInstallation)
			line()
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				actions = a.agentChromeControls(prepareChrome)
			})
		}, nil)
}

func agentBrowserName(engine browser.Engine) string {
	switch engine {
	case browser.Embedded:
		return tr("Built-in browser")
	case browser.Isolated:
		return tr("Isolated PinchTab")
	case browser.Chrome:
		return tr("Personal Chrome")
	default:
		return tr("Automatic")
	}
}

func (a *App) agentBrowserChoices(choose func(browser.Engine)) {
	d := &a.agentBrowser
	if d.session != "" {
		ui.Text(a.currentSession().Title).Key("agent-browser-session").
			Style(s.Width(s.Fill), s.SingleLine(true), s.FontWeight(600)).TooltipTruncated()
	}
	ui.DynamicOn(func() browser.Engine { return d.status.Get().Selected }, func(selected browser.Engine) {
		ui.RadioGroup(func() {
			for _, item := range []struct {
				engine     browser.Engine
				key, glyph string
			}{
				{browser.Automatic, "agent-browser-automatic", "magic-stick-3"},
				{browser.Embedded, "agent-browser-embedded", "monitor"},
				{browser.Isolated, "agent-browser-pinchtab", "widget"},
				{browser.Chrome, "agent-browser-chrome", "globe"},
			} {
				label, glyph := agentBrowserName(item.engine), item.glyph
				if selected == item.engine {
					glyph = "check"
				}
				controlModeSegment(label, label, glyph, selected == item.engine).Key(item.key).
					Disabled(func() bool {
						status := d.status.Get()
						return d.busy() || !status.CanSelect || item.engine == browser.Isolated && (!status.Installed || status.NeedsChrome)
					}).OnClick(func() { choose(item.engine) })
			}
		}).Key("agent-browser-options").Label(tr("Browser for this conversation")).
			Style(s.Width(s.Fill), s.Direction(s.Horizontal), s.Wrap(true), s.Gap(4), s.Align(s.Center))
	})
	statusText := func() string {
		status := d.status.Get()
		switch {
		case d.session == "":
			return tr("Open a conversation to choose its browser.")
		case !status.CanSelect:
			return tr("This conversation cannot switch browsers.")
		case status.Selected == browser.Chrome && status.ChromeOrigin == "":
			return tr("Chrome needs authorization before the next turn.")
		default:
			return tr("Next turn uses %s. Switching stops current actions.", agentBrowserName(status.Effective))
		}
	}
	ui.Text(statusText).Key("agent-browser-status").Role(ui.RoleStatus).Label(statusText).
		Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
}

func (a *App) agentBrowserInstallation() {
	d := &a.agentBrowser
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		version := func() string {
			status := d.status.Get()
			if status.Installed {
				return tr("PinchTab %s installed", status.Version)
			}
			if d.installing.Get() {
				return tr("Downloading and verifying PinchTab…")
			}
			return "PinchTab"
		}
		ui.Text(version).Key("agent-browser-version").Role(ui.RoleStatus).Label(version).Style(s.Grow(1), s.FontWeight(600))
		ui.Show(func() bool { return !d.status.Get().Installed }, func() {
			secondaryButton(tr("Install PinchTab")).Key("agent-browser-install").Disabled(d.installing.Get).OnClick(a.installAgentBrowser)
		})
	})
	ui.Show(func() bool {
		status := d.status.Get()
		return !status.Installed || status.NeedsChrome
	}, func() {
		hint := func() string {
			status := d.status.Get()
			if status.Installed && status.NeedsChrome {
				return tr("Install Chrome or Chromium, then restart GCode.")
			}
			return tr("Requires Chrome or Chromium.")
		}
		ui.Text(hint).Key("agent-browser-requirements").Role(ui.RoleStatus).Label(hint).
			Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) agentChromeControls(prepare *ui.Signal[bool]) ui.Element {
	d := &a.agentBrowser
	gap := design.Controls().ButtonGap
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(gap), s.Align(s.Center)).Children(func() {
		ui.Text(tr("Chrome extension")).Style(s.Grow(1), s.FontWeight(600))
		textButton(tr("Export extension and open folder")).Key("agent-browser-export").Disabled(d.busy).OnClick(a.exportAgentChrome)
	})
	ui.Show(func() bool { return d.status.Get().ChromeOrigin == "" }, func() {
		ui.Text(tr("Enable Developer mode at chrome://extensions.\nChoose Load unpacked and select the exported folder.")).
			Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
	})
	ui.Text(tr("Access is limited to this tab and origin (protocol, host and port).\nPage content goes to this conversation’s model. Close the tab or revoke access to disconnect.")).
		Style(s.Width(s.Fill))
	statusText := func() string {
		status := d.status.Get()
		switch {
		case status.ChromeOrigin != "":
			return tr("Authorized for %s", status.ChromeOrigin)
		case d.activity.Get() == browserInviting:
			return tr("Creating a one-time code…")
		case status.Pending:
			return tr("Code copied. Paste it in the target tab’s GCode extension within 2 minutes and allow access.\nClear the clipboard after pasting. Switching conversations cancels the request.")
		case prepare.Get():
			return tr("Use the button below, then paste the code in the target tab’s GCode extension within 2 minutes and allow access.")
		case status.Selected == browser.Chrome:
			return tr("Chrome access ended. Generate a new code or switch browsers.")
		default:
			return tr("Within 2 minutes, paste the code in the target tab’s GCode extension and allow access.")
		}
	}
	ui.Text(statusText).Key("agent-browser-chrome-status").Role(ui.RoleStatus).Label(statusText).
		Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
	return ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(gap), s.Align(s.Center)).Children(func() {
		ui.DynamicOn(func() bool {
			status := d.status.Get()
			return prepare.Get() && status.CanSelect && !status.Pending && status.ChromeOrigin == ""
		}, func(emphasize bool) {
			variant := designsystem.ButtonSecondary
			if emphasize {
				variant = designsystem.ButtonPrimary
			}
			designsystem.TextButton(tr("Generate and copy one-time code"), variant).Key("agent-browser-invite").
				Disabled(func() bool {
					status := d.status.Get()
					return d.busy() || !status.CanSelect || status.Pending || status.ChromeOrigin != ""
				}).OnClick(a.inviteAgentChrome)
		})
		ui.Show(func() bool {
			status := d.status.Get()
			return status.CanSelect && (status.Pending || status.ChromeOrigin != "")
		}, func() {
			ui.DynamicOn(func() bool { return d.status.Get().Pending }, func(pending bool) {
				label := tr("Revoke access")
				if pending {
					label = tr("Cancel authorization")
				}
				dangerButton(label).Key("agent-browser-revoke").Disabled(d.busy).
					OnClick(func() { a.selectAgentBrowser(browser.Automatic) })
			})
		})
	})
}
