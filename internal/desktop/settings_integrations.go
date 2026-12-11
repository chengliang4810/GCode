package desktop

import (
	"fmt"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type integrationUIState struct {
	Error                            string
	ProviderTarget, ExpandedProvider string
	RenameOpen                       bool
	RenameID, RenameText             string
	CopiedDevice                     string
	CopiedUntil                      time.Time
	LoginID, LoginCode               string
	APIProvider, APIKey              string
	APISaving                        bool
	Packs                            int
	GithubCopied                     bool
}

func (a *App) integrationTarget() string {
	if a.integrationUI.ProviderTarget != "" {
		return a.integrationUI.ProviderTarget
	}
	for _, d := range a.state.Devices {
		if d.Current {
			return d.ID
		}
	}
	return "local"
}

func (a *App) integrationCommand(kind, provider string) contracts.Command {
	return contracts.Command{Kind: kind, Integration: &contracts.IntegrationRequest{TargetID: a.integrationTarget(), ProviderID: provider}}
}

func (a *App) integrationSubtitle(text string) {
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(tr(text)).Style(style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5), style.TextColor(a.palette.Muted), style.Margin(-12, 8, 8, 8))
}
func (a *App) integrationLabel(label string) {
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.FontWeight(500), style.TextColor(a.palette.Muted), style.Margin(0, 0, 4, 0))
}

func (a *App) integrationToggle(key, label string, value, disabled bool, change func(bool)) {
	current := value
	// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
	a.controlSwitch(&current, tr(label), disabled, change)
}

func (a *App) integrationError(message, kind string, request *contracts.IntegrationRequest) {
	ui.Row().Style(style.Width(style.Fill), style.Padding(12, 16), style.Gap(10), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(message)).Style(style.Grow(1), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Readable(a.palette.Danger)))
		if kind != "" {
			textButton(tr("Retry")).OnClick(func() { a.dispatch(contracts.Command{Kind: kind, Integration: request}) })
		}
	})
}

func (a *App) integrationLoading(label string) {
	ui.Column().Style(style.Width(style.Fill), style.Padding(16), style.Gap(8)).Label(tr(label)).Children(func() {
		for _, width := range []float32{44, 66, 52} {
			// A loading placeholder is a small rounded bar, so it takes the
			// shared button corner rather than a page-local number.
			// TODO(mygo 1.0): .WidthPercent(width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Radius(design.Controls().ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.07)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Height(13), style.Width(style.Percent(width)), style.Radius(design.Controls().ButtonRadius), style.Background(a.palette.Text.Alpha(.07)))
		}
	})
}

func (a *App) integrationDialogs() {
	if !a.integrationHasSurface() {
		return
	}
	s := &a.integrationUI
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep s.RenameOpen in a *ui.Signal and pass it
	ui.DialogBase(&s.RenameOpen, func(back, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		back.Background(style.RGBA(0, 0, 0, .35))
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(360).Padding(20).Radius(16)
		a.floatingSurface(panel, 16)
		ui.Column().Style(style.Gap(12)).Children(func() {
			ui.Text(tr("Rename device")).Style(style.FontSize(design.TextSize(design.TextLarge)), style.FontWeight(600))
			designsystem.TextInput(&s.RenameText).Label(tr("Device name")).Placeholder(tr("Device name")).AutoFocus().OnSubmit(func() { a.renameDevice() })
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				textButton(tr("Cancel")).OnClick(func() { s.RenameOpen = false })
				textButton(tr("Rename")).Disabled(strings.TrimSpace(s.RenameText) == "").OnClick(a.renameDevice)
			})
		})
	})
	login := a.state.Integrations.Login
	if login == nil || login.State == "completed" {
		return
	}
	if s.LoginID != login.ID {
		s.LoginID = login.ID
		s.LoginCode = ""
	}
	name := login.ProviderID
	for _, p := range a.state.Providers {
		if p.ID == login.ProviderID {
			name = p.Name
		}
	}
	title := tr("Sign in to ") + name
	if login.LoginProvider != "" {
		for _, d := range a.state.Integrations.Providers {
			if d.ProviderID == login.ProviderID && d.TargetID == login.TargetID {
				for _, option := range d.LoginOptions {
					if option.ID == login.LoginProvider {
						title = tr("Sign in to ") + option.Label + tr(" for ") + name
					}
				}
			}
		}
	}
	open := true
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.DialogBase(&open, func(back, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		back.Background(style.RGBA(0, 0, 0, .35))
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(360).Padding(20).Radius(16).Label(tr(title))
		a.floatingSurface(panel, 16)
		ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			ui.Text(tr(title)).Style(style.FontSize(design.TextSize(design.TextLarge)), style.FontWeight(600))
			copy := "Finish signing in in your browser."
			if login.ProviderID == "claude" {
				copy = "Finish signing in to Claude in your browser. The new login is saved next to your current one — nothing changes until you switch."
			}
			if login.ProviderID == "openai" {
				copy = "Finish signing in to ChatGPT in your browser. The new login is saved next to your current one — nothing changes until you switch."
			}
			if login.Kind == "code" {
				copy = "Your browser opened Claude's sign-in page. Approve access, then paste the code Anthropic shows you below. Your current login is untouched until you switch."
			}
			if login.TargetID == "cloud-1" {
				provider := "Claude"
				if login.ProviderID == "openai" {
					provider = "ChatGPT"
				}
				copy = tr("Finish signing in to ") + provider + tr(" in your browser. The login is stored for Cloud and becomes the account every Cloud machine uses; this computer's login is untouched.")
			}
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr(copy)).Style(style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5), style.TextColor(a.palette.Muted))
			req := &contracts.IntegrationRequest{TargetID: login.TargetID, ProviderID: login.ProviderID}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if login.State == "failed" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(login.Error).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Readable(a.palette.Danger)))
			} else {
				textButton(tr("Reopen the sign-in page")).OnClick(func() { a.dispatch(contracts.Command{Kind: "provider.login.poll", ID: login.ID, Integration: req}) })
				if login.Kind == "code" {
					designsystem.TextInput(&s.LoginCode).Label(tr("Authorization code")).Placeholder(tr("Paste the authorization code")).AutoFocus().OnSubmit(func() {
						a.dispatch(contracts.Command{Kind: "provider.login.submit", ID: login.ID, Text: s.LoginCode, Integration: req})
					})
				} else {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("Waiting for you to finish in the browser…")).Style(style.Margin(8, 0, 0, 0), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
					if login.UserCode != "" {
						// TODO(mygo 1.0): .Font(a.state.Settings.Appearance.CodeFont) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(login.UserCode).Selectable().Style(style.Font(a.state.Settings.Appearance.CodeFont), style.FontSize(design.TextSize(design.TextXL)))
					}
				}
			}
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Margin(8, 0, 0, 0), style.Justify(style.End)).Children(func() {
				label := "Cancel"
				if login.State == "failed" {
					label = "Close"
				}
				textButton(tr(label)).OnClick(func() { a.dispatch(contracts.Command{Kind: "provider.login.cancel", ID: login.ID, Integration: req}) })
				if login.State == "failed" {
					textButton(tr("Retry")).OnClick(func() { a.dispatch(contracts.Command{Kind: "provider.login.retry", Integration: req}) })
				} else if login.Kind == "code" {
					textButton(tr("Add account")).Disabled(strings.TrimSpace(s.LoginCode) == "").OnClick(func() {
						a.dispatch(contracts.Command{Kind: "provider.login.submit", ID: login.ID, Text: s.LoginCode, Integration: req})
					})
				}
			})
		})
	})
	if !open {
		a.dispatch(contracts.Command{Kind: "provider.login.cancel", ID: login.ID, Integration: &contracts.IntegrationRequest{TargetID: login.TargetID, ProviderID: login.ProviderID}})
	}
}

func (a *App) renameDevice() {
	s := &a.integrationUI
	if strings.TrimSpace(s.RenameText) == "" {
		return
	}
	a.dispatch(contracts.Command{Kind: "device.rename", ID: s.RenameID, Name: s.RenameText})
}

func (a *App) integrationCommandFinished(cmd contracts.Command, err error) bool {
	if !contracts.IsIntegrationCommand(cmd.Kind) {
		return false
	}
	state := &a.integrationUI
	if err != nil {
		state.Error = err.Error()
		state.APISaving = false
		return true
	}
	state.Error = ""
	if cmd.Kind == "device.rename" {
		state.RenameOpen = false
	}
	if cmd.Kind == "provider.apiKey.save" {
		state.APISaving = false
		state.APIProvider = ""
		state.APIKey = ""
	}
	return true
}

func (a *App) integrationHasSurface() bool {
	return a.integrationUI.RenameOpen || a.state.Integrations.Login != nil && a.state.Integrations.Login.State != "completed"
}

func integrationCredits(value float64) string {
	raw := fmt.Sprintf("%.0f", value)
	for i := len(raw) - 3; i > 0; i -= 3 {
		raw = raw[:i] + "," + raw[i:]
	}
	return raw
}
func integrationPrice(cents int) string {
	if cents%100 == 0 {
		return fmt.Sprintf("$%d", cents/100)
	}
	return fmt.Sprintf("$%.2f", float64(cents)/100)
}
func integrationHours(credits float64, language ...string) string {
	lang := "en"
	if len(language) > 0 {
		lang = language[0]
	}
	return i18n.In(lang, "about %s hours", integrationCredits(credits/60))
}
