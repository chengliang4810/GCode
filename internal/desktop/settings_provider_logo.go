package desktop

import (
	"context"
	"errors"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/providerlogo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) openProviderLogo() {
	a.dismissProviderLogo()
	state := &a.modelsUI
	state.logoOpen, state.logoProvider = true, state.inlineID
}

func (a *App) dismissProviderLogo() {
	state := &a.modelsUI
	if state.logoCancel != nil {
		state.logoCancel()
	}
	state.logoCancel = nil
	state.logoOpen, state.logoLoading = false, false
	state.logoProvider, state.logoError = "", ""
	state.logoRequest++
}

func (a *App) chooseProviderLogo(logo string) {
	a.runtimeUI.provider.Logo = logo
	a.markInlineProviderDirty()
	a.saveInlineProvider()
	a.dismissProviderLogo()
}

func (a *App) fetchProviderLogo() {
	state := &a.modelsUI
	service, ok := a.service.(contracts.ProviderLogoService)
	if !ok {
		state.logoError = a.t("Website logo fetching is unavailable.")
		return
	}
	baseURL := strings.TrimSpace(a.runtimeUI.provider.BaseURL)
	previousLogo := a.runtimeUI.provider.Logo
	providerID := state.inlineID
	state.logoRequest++
	request := state.logoRequest
	state.logoLoading, state.logoError = true, ""
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	state.logoCancel = cancel
	a.backgroundTask(func() func() {
		defer cancel()
		logo, err := service.FetchProviderLogo(ctx, baseURL)
		// Decode away from painting before replacing the current selection.
		if err == nil {
			image := loadMedia(logo)
			if image.svg == nil && image.bitmap == nil {
				err = errors.New("The website logo cannot be displayed.")
			}
		}
		return func() {
			current := &a.modelsUI
			if !current.logoOpen || current.logoRequest != request ||
				current.inlineID != providerID || current.selected != providerID {
				return
			}
			if a.route != "settings" || a.section != "Model settings" {
				a.dismissProviderLogo()
				return
			}
			current.logoLoading, current.logoCancel = false, nil
			if strings.TrimSpace(a.runtimeUI.provider.BaseURL) != baseURL || a.runtimeUI.provider.Logo != previousLogo {
				current.logoError = a.t("The provider changed while fetching its logo. Please retry.")
				return
			}
			if err != nil {
				current.logoError = a.t(err.Error())
				return
			}
			a.chooseProviderLogo(logo)
		}
	})
}

func (a *App) providerLogoDialog() {
	state := &a.modelsUI
	if !state.logoOpen {
		if state.logoCancel != nil {
			a.dismissProviderLogo()
		}
		return
	}
	if state.logoProvider != state.inlineID || state.selected != state.inlineID {
		a.dismissProviderLogo()
		return
	}
	a.settingsDialogWithFooter("provider-logo-dialog", "Provider logo", &state.logoOpen, 480, func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
			for _, brand := range providerlogo.Brands() {
				// TODO(mygo 1.0): controlProviderLogoChoice no longer takes a context: give the key to the element it makes with .Key
				controlProviderLogoChoice(brand.Name, a.runtimeUI.provider.Logo == brand.ID).
					Disabled(state.logoLoading || a.modelSettingsBusy()).
					Children(func() {
						providerLogo(brand.ID, 20)
					}).OnClick(func() { a.chooseProviderLogo(brand.ID) })
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state.logoLoading {
			ui.Text(tr("Fetching website logo…")).Key("provider-logo-loading").Style(s.Width(s.Fill))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state.logoError != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(state.logoError).Key("provider-logo-error").Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
		}
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): secondaryButton no longer takes a context: give the key to the element it makes with .Key
			secondaryButton(tr("Fetch from website")).
				Disabled(state.logoLoading || a.modelSettingsBusy() || strings.TrimSpace(a.runtimeUI.provider.BaseURL) == "").
				OnClick(a.fetchProviderLogo)
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Use default icon")).
				Disabled(state.logoLoading || a.modelSettingsBusy()).OnClick(func() { a.chooseProviderLogo("") })
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).OnClick(a.dismissProviderLogo)
		})
	})
	if !state.logoOpen {
		a.dismissProviderLogo()
	}
}
