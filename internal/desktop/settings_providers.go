package desktop

import (
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) providerSettings() {
	if a.state.Runtime != nil {
		a.customProviderSettings()
		return
	}
	revision := a.integrationUI.pageUpdates()
	ui.Dynamic(func() {
		revision.Get()
		a.providerSettingsContent()
	})
}

func (a *App) providerSettingsContent() {
	state := a.state.Integrations
	selectTarget := func(id string) {
		view := &a.integrationUI
		view.ProviderTarget, view.ExpandedProvider = id, ""
		view.APIProvider, view.APIKey = "", ""
		view.refreshPage()
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 8), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Device")).Style(s.TextColor(a.palette.Muted))
		ui.Spacer()
		label := tr("This device")
		for _, d := range a.state.Devices {
			if d.ID == a.integrationTarget() {
				label = a.deviceDisplayName(d)
			}
		}
		if a.integrationTarget() == "cloud-1" {
			label = tr("Cloud")
		}
		controlMenuButton(label, func(menu *ui.Menu) {
			for _, d := range a.state.Devices {
				if d.Platform == "cloud" {
					continue
				}
				// TODO(mygo 1.0): this handler changes a.integrationUI.ProviderTarget, a.integrationUI.ExpandedProvider, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				menu.Item(a.deviceDisplayName(d)).Checked(d.ID == a.integrationTarget()).OnClick(func() {
					selectTarget(d.ID)
				})
			}
			if a.state.User.SignedIn && a.state.Integrations.Cloud.State == "ready" {
				menu.Separator()
				menu.Item(tr("Cloud")).Checked(a.integrationTarget() == "cloud-1").OnClick(func() {
					selectTarget("cloud-1")
				})
			}
		}).Label(tr("Provider device"))
		iconButton("refresh", tr("Check for agents and updates")).OnClick(func() { a.dispatch(contracts.Command{Kind: "providers.refresh"}) })
	})
	if state.ProvidersState == contracts.LoadLoading {
		a.integrationLoading("Loading providers")
		return
	}
	if state.ProvidersState == contracts.LoadError {
		a.settingsCard(func() { a.integrationError(state.ProvidersError, "providers.refresh", nil) })
		return
	}
	a.settingsCard(func() {
		first := true
		for _, p := range a.state.Providers {
			d, ok := a.providerDetails(p.ID)
			if !ok {
				continue
			}
			if !first {
				line()
			}
			first = false
			a.providerRow(p, d)
			if d.Enabled && a.integrationUI.ExpandedProvider == p.ID {
				a.providerDetailsView(p, d)
			}
		}
	})
}

func (a *App) providerDetails(id string) (contracts.ProviderDetails, bool) {
	for _, d := range a.state.Integrations.Providers {
		if d.TargetID == a.integrationTarget() && d.ProviderID == id {
			if d.TargetID == "local" {
				for _, p := range a.state.Providers {
					if p.ID == id {
						d.Enabled = p.Enabled
					}
				}
			}
			return d, true
		}
	}
	return contracts.ProviderDetails{}, false
}

func (a *App) providerRow(p contracts.Provider, d contracts.ProviderDetails) {
	cloud := a.integrationTarget() == "cloud-1"
	expanded := d.Enabled && a.integrationUI.ExpandedProvider == p.ID
	ui.Row().Key("provider-"+p.ID).Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
		trigger := designsystem.RowButton().Label(p.Name+tr(" preferences")).Style(s.Grow(1), s.MinWidth(0)).Disabled(!d.Enabled).OnClick(func() {
			if expanded {
				a.integrationUI.ExpandedProvider = ""
			} else {
				a.integrationUI.ExpandedProvider = p.ID
			}
			a.integrationUI.refreshPage()
		})
		trigger.Children(func() {
			// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.06)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(36), s.Height(36), s.Radius(10), s.Background(a.palette.Text.Alpha(.06)), s.Align(s.Center), s.Justify(s.Center)).Children(func() { providerLogo(p.Logo, 16) })
			ui.Column().Style(s.Grow(1), s.Align(s.Start), s.Gap(3)).Children(func() {
				ui.Text(p.Name).Style(s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500), s.LineHeight(1.5))
				meta := providerVersion(d)
				if cloud {
					count := 0
					for _, account := range a.state.Integrations.Accounts {
						if account.ProviderID == p.ID && account.TargetID == d.TargetID {
							count++
						}
					}
					meta = "No account"
					if count == 1 {
						meta = "1 account"
					} else if count > 1 {
						meta = fmt.Sprintf(tr("%d accounts"), count)
					}
				}
				if !d.Installed {
					meta = tr("Install the ") + providerCLI(p.ID) + tr(" CLI to enable")
				}
				if d.InstallState == "installing" {
					meta = tr("Installing ") + p.Name + "…"
				}
				if d.Error != "" {
					meta = d.Error
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if meta != "" {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr(meta)).Style(s.TextColor(a.palette.Muted))
				}
			})
			if d.Enabled {
				glyph := "alt-arrow-down"
				if expanded {
					glyph = "alt-arrow-up"
				}
				icon(glyph, 12)
			}
		})
		if !cloud {
			if d.InstallState == "installing" {
				textButton(tr("Cancel")).Label(tr("Cancel installing ") + p.Name).OnClick(func() { a.dispatch(a.integrationCommand("provider.install.cancel", p.ID)) })
			} else if !d.Installed && d.CanInstall {
				textButton(tr("Install")).Label(tr("Install ") + p.Name).OnClick(func() { a.dispatch(a.integrationCommand("provider.install", p.ID)) })
			} else if d.UpdateState == "available" || d.UpdateState == "failed" {
				label := "Update"
				if d.UpdateState == "failed" {
					label = "Retry update"
				}
				textButton(tr(label)).Label(tr(label) + " " + p.Name).OnClick(func() { a.dispatch(a.integrationCommand("provider.update", p.ID)) })
			} else if d.UpdateState == "downloading" {
				textButton(tr("Cancel")).Label(tr("Cancel updating ") + p.Name).OnClick(func() { a.dispatch(a.integrationCommand("provider.update.cancel", p.ID)) })
			}
			enabled := 0
			for _, other := range a.state.Providers {
				if x, ok := a.providerDetails(other.ID); ok && x.Enabled && x.Installed {
					enabled++
				}
			}
			disabled := d.Enabled && d.Installed && enabled == 1 || !d.Enabled && !d.Installed
			a.integrationToggle("provider-toggle-"+p.ID, tr("Enable ")+p.Name, d.Enabled, disabled, func(on bool) { cmd := a.integrationCommand("provider.enable", p.ID); cmd.Enabled = on; a.dispatch(cmd) })
		}
	})
}

func providerCLI(id string) string {
	switch id {
	case "claude":
		return "claude"
	case "openai":
		return "codex"
	case "cursor":
		return "cursor-agent"
	}
	return id
}
func providerVersion(d contracts.ProviderDetails) string {
	switch d.UpdateState {
	case "downloading":
		return "Downloading…"
	case "updated":
		return "Updated"
	case "failed":
		return "Update failed"
	case "available":
		return "v" + d.Version + " → v" + d.LatestVersion
	}
	if d.Version != "" {
		return "v" + d.Version
	}
	return ""
}

func (a *App) providerDetailsView(p contracts.Provider, d contracts.ProviderDetails) {
	ui.Column().Key("provider-details-"+p.ID).Style(s.Width(s.Fill), s.Padding(0, 16, 16, 64), s.Gap(20)).Children(func() {
		if d.CanSwitchSubagents && d.TargetID != "cloud-1" {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				a.integrationLabel("Delegation")
				a.providerPreferenceRow("Native subagents", "Off: delegate through side chats, from each chat's next turn.", func() {
					a.integrationToggle(p.ID+"native-subagents", p.Name+tr(": Native subagents"), d.NativeSubagents, false, func(on bool) {
						cmd := a.integrationCommand("provider.preference", p.ID)
						cmd.Name = "subagents"
						cmd.Enabled = on
						a.dispatch(cmd)
					})
				})
			})
		}
		if d.TargetID != "cloud-1" && d.Installed {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				a.integrationLabel("Updates")
				detail, label := "Install only when you choose Update.", "Notify"
				switch d.UpdatePolicy {
				case "autoWhenIdle":
					detail, label = "Install automatically after active runs finish.", "Auto when idle"
				case "off":
					detail, label = "Don't check for new versions.", "Off"
				}
				a.providerPreferenceRow("Update policy", detail, func() {
					controlMenuButton(label, func(menu *ui.Menu) {
						for _, option := range []settingOption{{"notify", "Notify"}, {"autoWhenIdle", "Auto when idle"}, {"off", "Off"}} {
							menu.Item(tr(option.label)).Checked(d.UpdatePolicy == option.value).OnClick(func() {
								cmd := a.integrationCommand("provider.preference", p.ID)
								cmd.Name = "updatePolicy"
								cmd.Integration.Value = option.value
								a.dispatch(cmd)
							})
						}
					}).Label(p.Name + tr(" update policy")).Style(s.Width(136))
				})
			})
		}
		a.providerAccounts(p, d)
	})
}

func (a *App) providerAccounts(p contracts.Provider, d contracts.ProviderDetails) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			a.integrationLabel("Accounts")
			ui.Spacer()
			iconButton("refresh", tr("Refresh accounts")).OnClick(func() { a.dispatch(a.integrationCommand("provider.accounts.refresh", p.ID)) })
		})
		if d.Warning != "" {
			// A recoverable notice, not a failure: it warns, it does not fail.
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(d.Warning).Style(s.TextColor(a.palette.Readable(a.palette.Warning)))
		}
		if d.AccountNote != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(d.AccountNote).Style(s.TextColor(a.palette.Muted), s.Margin(4, 0, 0, 0))
		}
		if d.AccountsState == contracts.LoadLoading {
			a.integrationLoading("Loading accounts")
			return
		}
		if d.AccountsState == contracts.LoadError {
			a.integrationError(d.AccountsError, "provider.accounts.refresh", &contracts.IntegrationRequest{TargetID: d.TargetID, ProviderID: p.ID})
			return
		}
		count := 0
		for _, account := range a.state.Integrations.Accounts {
			if account.ProviderID != p.ID || account.TargetID != d.TargetID {
				continue
			}
			if count > 0 {
				line()
			}
			count++
			a.providerAccountRow(account)
		}
		if count == 0 || !d.SingleLogin {
			if count > 0 {
				line()
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 0), s.Gap(4)).Children(func() {
				options := d.LoginOptions
				if len(options) == 0 {
					options = []contracts.ProviderLoginOption{{}}
				}
				for _, option := range options {
					label := "Add account"
					if count == 0 {
						label = tr("Connect a ") + p.Name + tr(" account")
					}
					if option.ID != "" {
						label = tr("Add ") + option.Label + tr(" account")
						if count == 0 {
							label = tr("Connect ") + option.Label
						}
					}
					textButton("+ " + tr(label)).Label(tr(label)).OnClick(func() {
						cmd := a.integrationCommand("provider.login.start", p.ID)
						cmd.Integration.Value = option.ID
						a.dispatch(cmd)
					})
				}
				if d.TargetID == "cloud-1" && (p.ID == "claude" || p.ID == "openai") && a.integrationUI.APIProvider != p.ID {
					key := "Anthropic API key"
					if p.ID == "openai" {
						key = "OpenAI API key"
					}
					textButton(tr("+ Add ") + tr(key)).Label(tr("Add ") + tr(key)).OnClick(func() {
						a.integrationUI.APIProvider, a.integrationUI.APIKey = p.ID, ""
						a.integrationUI.refreshPage()
					})
				}
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.integrationUI.APIProvider == p.ID {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(8, 0)).Children(func() {
				key := ui.NewSignal(a.integrationUI.APIKey)
				designsystem.TextInputSignal(key).Password(true).Placeholder(tr("Paste an API key")).
					OnChange(func() { a.integrationUI.APIKey = key.Peek() }).Element.Label(tr("API key")).AutoFocus()
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Stored encrypted in your account for Cloud. It becomes the account used by your Cloud sessions.")).Style(s.TextColor(a.palette.Muted))
				ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
					textButton(tr("Cancel")).OnClick(func() {
						a.integrationUI.APIProvider, a.integrationUI.APIKey = "", ""
						a.integrationUI.refreshPage()
					})
					saving := ui.NewSignal(a.integrationUI.APISaving)
					textButton(tr("Save key")).Disabled(func() bool { return strings.TrimSpace(key.Get()) == "" || saving.Get() }).OnClick(func() {
						cmd := a.integrationCommand("provider.apiKey.save", p.ID)
						cmd.Text = a.integrationUI.APIKey
						a.integrationUI.APISaving = true
						saving.Set(true)
						a.dispatch(cmd)
					})
				})
			})
		}
	})
}

func (a *App) providerAccountRow(account contracts.ProviderAccount) {
	ui.Row().Key("account-"+account.ID).Style(s.Width(s.Fill), s.MinHeight(64), s.Padding(10, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
		color := s.Transparent
		if account.InUse {
			color = a.palette.Accent
		}
		initial := "?"
		if chars := []rune(account.Email); len(chars) > 0 {
			initial = strings.ToUpper(string(chars[0]))
		}
		ui.Box().Style(s.Width(32), s.Height(32), s.Radius(16), s.BorderWidth(1.5), s.BorderColor(color), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.09)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(25), s.Height(25), s.Radius(12.5), s.Background(a.palette.Text.Alpha(.09)), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Text(initial).Style(s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500)) })
		})
		name := account.Email
		if name == "" {
			name = "Unknown account"
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(name).Style(s.SingleLine(true))
			ui.Row().Style(s.Gap(6)).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(account.Plan).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
				if account.InUse {
					// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Accent)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("In use")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Accent)))
				}
				if len(account.Usage) == 0 && account.ReportsUsage {
					reason := account.UsageError
					if reason == "" {
						reason = "Usage unavailable"
					}
					if account.UsageState == contracts.LoadLoading {
						reason = "Checking usage…"
					}
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr(reason)).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
				}
			})
		})
		ui.Column().Style(s.Width(190), s.Gap(2)).Children(func() {
			for i, window := range account.Usage {
				if i >= 2 {
					break
				}
				fraction := max(0, min(1, window.UsedPercent/100))
				// The reading keeps the semantic color; the bar is filled with
				// the theme's own muted tone of it, not an alpha overlay.
				color, fill := a.palette.Muted, a.palette.Muted.Alpha(.8)
				if fraction >= .95 {
					color, fill = a.palette.Danger, a.palette.DangerMuted
				} else if fraction >= .80 {
					color, fill = a.palette.Warning, a.palette.WarningMuted
				}
				ui.Row().Style(s.Height(16), s.Gap(8), s.Align(s.Center)).Tooltip(tr(window.Label) + tr(": resets ") + tr(date(window.ResetsAt.Local(), "Mon 3:04 PM"))).Children(func() {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(window.Label).Style(s.Width(52), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted), s.SingleLine(true))
					// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Width(88), s.Height(4), s.Radius(2), s.Background(a.palette.Text.Alpha(.08))).Children(func() {
						if fraction > 0 {
							// TODO(mygo 1.0): .Width(88 * float32(max(.015, fraction))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Background(fill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(s.Width(88*float32(max(.015, fraction))), s.Height(4), s.Radius(2), s.Background(fill))
						}
					})
					// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Textf(tr("%.0f%%"), window.UsedPercent).Style(s.Width(34), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(color), s.TextAlign(s.End))
				})
			}
		})
		iconButton("menu-dots", tr("Actions for ")+name).Menu(func(menu *ui.Menu) {
			req := &contracts.IntegrationRequest{TargetID: account.TargetID, ProviderID: account.ProviderID, AccountID: account.ID}
			menu.Item(tr("Switch to this account")).Disabled(account.InUse || !account.Switchable).OnClick(func() {
				a.dispatch(contracts.Command{Kind: "provider.account.switch", Integration: req})
			})
			menu.Item(tr("Remove account")).Disabled(!account.CanRemove).OnClick(func() {
				a.dispatch(contracts.Command{Kind: "provider.account.remove", Integration: req})
			})
		})
	})
}

func (a *App) providerPreferenceRow(title, description string, control func()) {
	ui.Row().Key("provider-preference-"+title).Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(10, 0), s.Gap(16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(tr(title)).Style(s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500), s.LineHeight(1.5))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr(description)).Style(s.TextColor(a.palette.Muted))
		})
		control()
	})
}
