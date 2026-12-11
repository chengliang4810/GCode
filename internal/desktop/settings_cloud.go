package desktop

import (
	"fmt"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) cloudSettings() {
	a.integrationSubtitle("Run your agents in cloud sandboxes.")
	if a.cloudPageRevision == nil {
		a.cloudPageRevision = ui.NewSignal(uint64(0))
	}
	ui.DynamicOn(a.cloudPageRevision.Get, func(uint64) { a.cloudSettingsBody() })
}

func (a *App) refreshCloudPage() {
	if a.cloudPageRevision != nil {
		a.cloudPageRevision.Update(func(value uint64) uint64 { return value + 1 })
	}
}

func (a *App) cloudSettingsBody() {
	c := ui.Current()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.cloudPage.error != "" {
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.cloudPage.error).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
	}
	v := a.state.Integrations.Cloud
	if a.cloudPage.busy == "cloud.enable" {
		v.State = "provisioning"
	}
	if v.LoadState == contracts.LoadLoading {
		a.integrationLoading("Checking Cloud")
		return
	}
	if v.LoadState == contracts.LoadError {
		a.settingsCard(func() { a.cloudSettingsError(tr("Couldn't check Cloud: ")+v.Error, "cloud.refresh") })
		return
	}
	if !v.Available || !a.state.User.SignedIn {
		a.settingsCard(func() {
			a.settingsRow("Cloud", "Cloud needs a signed-in account with sync turned on.", func() {})
		})
		return
	}
	switch v.State {
	case "error":
		a.settingsCard(func() { a.integrationError(v.Error, "cloud.retry", nil) })
	case "provisioning", "deleting":
		label := "Turning on Cloud…"
		if v.State == "deleting" {
			label = "Turning off Cloud…"
		}
		a.settingsCard(func() { a.settingsRow("Cloud", label, func() {}) })
	}
	a.cloudUsage(v)
	sectionTitle(tr("GitHub"))
	a.settingsCard(func() {
		g := v.Github
		message, label := "Not connected", "Connect"
		disabled := v.State != "ready"
		if disabled {
			message = "Turn on Cloud to connect GitHub."
		}
		switch g.State {
		case "waiting":
			message, label = "Waiting for you to approve on GitHub…", "Cancel"
		case "loading":
			message, label = "Checking GitHub…", "Connect"
		case "failed":
			message, label = g.Error, "Try again"
		case "needsReconnect":
			message, label = "Needs reconnect", "Reconnect"
		case "connected":
			message, label = g.Account, "Disconnect"
		case "notAuthorized":
			message, label = g.Account, "Connect"
		}
		a.settingsRow("GitHub", message, func() {
			textButton(tr(label)).Disabled(disabled).OnClick(func() {
				kind := "cloud.github.start"
				switch g.State {
				case "waiting":
					kind = "cloud.github.cancel"
				case "connected":
					kind = "cloud.github.disconnect"
				}
				if g.State == "notAuthorized" {
					a.dispatch(contracts.Command{Kind: "cloud.authorize", Enabled: true, Integration: &contracts.IntegrationRequest{ProviderID: "github"}})
				} else {
					a.dispatch(contracts.Command{Kind: kind})
				}
			})
		}, func() {
			// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.06)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(36), s.Height(36), s.Radius(10), s.Background(a.palette.Text.Alpha(.06)), s.Align(s.Center), s.Justify(s.Center)).Children(func() { icon("github-mark", 16) })
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if g.State == "waiting" {
			line()
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8)).Children(func() {
				ui.Text(tr("Enter this code on GitHub")).Style(s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Approve GCode there; this page moves on by itself.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
				// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
				services := c
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					controlCodeButton(g.UserCode, a.state.Settings.Appearance.CodeFont).Label(tr("Copy GitHub code ") + g.UserCode).OnClick(func() {
						services.WriteClipboard(g.UserCode)
						a.integrationUI.GithubCopied = true
						a.refreshCloudPage()
					})
					if a.integrationUI.GithubCopied {
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(tr("Copied")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
					}
					ui.Spacer()
					textButton(tr("Open GitHub")).OnClick(func() { a.dispatch(contracts.Command{Kind: "cloud.github.poll"}) })
				})
			})
		}
		if g.State == "connected" {
			a.cloudRepositories(v)
		}
	})
}

func (a *App) cloudRepositories(v contracts.CloudSettingsState) {
	line()
	message := "None yet: choose the repositories Cloud sessions can open."
	if len(v.Repositories) == 1 {
		message = "Cloud sessions can open 1 repository."
	} else if len(v.Repositories) > 1 {
		message = fmt.Sprintf(tr("Cloud sessions can open %d repositories."), len(v.Repositories))
	}
	if v.RepositoriesState == contracts.LoadLoading {
		message = "Checking which repositories Cloud can open…"
	}
	a.settingsRow("Repositories", message, func() {
		iconButton("refresh", tr("Check repositories again")).OnClick(func() { a.dispatch(contracts.Command{Kind: "cloud.repositories.refresh"}) })
		textButton(tr("Choose on GitHub")).OnClick(func() { a.dispatch(contracts.Command{Kind: "cloud.repositories.choose"}) })
	})
	for _, repo := range v.Repositories {
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(6), s.Align(s.Center)).Children(func() {
			icon("folder", 14)
			ui.Text(repo.Name).Style(s.FontSize(design.TextSize(design.TextBase)), s.Grow(1))
			if repo.Private {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.06)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Private")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.Padding(2, 5), s.Radius(4), s.Background(a.palette.Text.Alpha(.06)))
			}
		})
	}
}

func (a *App) cloudUsage(v contracts.CloudSettingsState) {
	if len(v.Usage) == 0 {
		return
	}
	sectionTitle(tr("Usage"))
	total, peak := float64(0), float64(1)
	for _, day := range v.Usage {
		total += day.Credits
		peak = max(peak, day.Credits)
	}
	a.settingsCard(func() {
		a.settingsRow(integrationCredits(total)+tr(" credits used"), integrationCredits(a.state.Integrations.Billing.Credits.Total)+tr(" credits left"), func() {
			label := "Last 7 days"
			options := []settingOption{{"7d", "Last 7 days"}, {"30d", "Last 30 days"}, {"thisMonth", "This month"}, {"lastMonth", "Last month"}, {"90d", "Last 90 days"}}
			for _, o := range options {
				if o.value == v.UsageRange {
					label = o.label
				}
			}
			controlMenuButton(tr(label), func(menu *ui.Menu) {
				for _, o := range options {
					menu.Item(tr(o.label)).Checked(v.UsageRange == o.value).OnClick(func() {
						a.dispatch(contracts.Command{Kind: "cloud.usage", Integration: &contracts.IntegrationRequest{Value: o.value}})
					})
				}
			}).Label(tr("Usage range")).Style(s.Width(128))
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16, 12, 16), s.Gap(6)).Children(func() {
			gap := float32(3)
			if len(v.Usage) > 45 {
				gap = 1
			}
			ui.Row().Style(s.Width(s.Fill), s.Height(88), s.Gap(gap), s.Align(s.End)).Label(tr("Cloud usage chart")).Children(func() {
				for _, day := range v.Usage {
					height := float32(2)
					color := a.palette.Text.Alpha(.06)
					if day.Credits > 0 {
						height = 88 * float32(max(.04, day.Credits/peak))
						color = a.palette.Accent.Alpha(.85)
					}
					// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Grow(1), s.MinWidth(1), s.Height(height), s.Radius(2), s.Background(color)).Tooltip(tr(date(day.Day, "Jan 2")) + ", " + fmt.Sprintf(tr("%s credits"), integrationCredits(day.Credits)))
				}
			})
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(date(v.Usage[0].Day, "Jan 2")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				ui.Spacer()
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(date(v.Usage[len(v.Usage)-1].Day, "Jan 2")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			})
		})
	})
}
