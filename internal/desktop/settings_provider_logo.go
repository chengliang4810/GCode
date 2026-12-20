package desktop

import (
	"context"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/providerlogo"
	"gcode/internal/providerurl"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (s *modelSettingsState) logoVisibility() *ui.Signal[bool] {
	if s.logoVisible == nil {
		s.logoVisible = ui.NewSignal(false)
	}
	return s.logoVisible
}

func (a *App) openProviderLogo() {
	a.dismissProviderLogo()
	state := &a.modelsUI
	if state.inlineID == "" || state.selected != state.inlineID {
		return
	}
	state.logoOpen = true
	state.logoVisibility().Set(true)
}

func (a *App) dismissProviderLogo() {
	state := &a.modelsUI
	if state.logoCancel != nil {
		state.logoCancel()
	}
	state.logoCancel = nil
	state.logoOpen, state.logoLoading = false, false
	state.logoError = ""
	state.logoRequest++
	state.logoVisibility().Set(false)
}

func (a *App) chooseProviderLogo(logo string) {
	a.runtimeUI.provider.Logo = logo
	a.markInlineProviderDirty()
	a.saveInlineProvider()
	a.dismissProviderLogo()
}

func (a *App) canFetchProviderLogo() bool {
	state := &a.modelsUI
	state.providerUpdates().Get()
	if !state.logoOpen || state.logoLoading || a.modelSettingsBusy() || state.inlineConflict {
		return false
	}
	_, err := providerurl.Parse(strings.TrimSpace(a.runtimeUI.provider.BaseURL))
	return err == nil
}

func (a *App) fetchProviderLogo() {
	if !a.canFetchProviderLogo() {
		return
	}
	state := &a.modelsUI
	service, ok := a.service.(contracts.ProviderLogoService)
	if !ok {
		state.logoError = a.t("Website logo fetching is unavailable.")
		state.refreshProviders()
		return
	}
	baseURL := strings.TrimSpace(a.runtimeUI.provider.BaseURL)
	previousLogo := a.runtimeUI.provider.Logo
	providerID := state.inlineID
	state.logoRequest++
	request := state.logoRequest
	state.logoLoading, state.logoError = true, ""
	state.refreshProviders()
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	state.logoCancel = cancel
	a.backgroundTask(func() func() {
		defer cancel()
		logo, err := service.FetchProviderLogo(ctx, baseURL)
		var message string
		if err != nil {
			message = err.Error()
		} else if image := loadMedia(logo); image.svg == nil && image.bitmap == nil {
			message = "The website logo cannot be displayed."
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
			defer current.refreshProviders()
			if strings.TrimSpace(a.runtimeUI.provider.BaseURL) != baseURL || a.runtimeUI.provider.Logo != previousLogo {
				current.logoError = a.t("The provider changed while fetching its logo. Please retry.")
				return
			}
			if message != "" {
				current.logoError = a.t(message)
				return
			}
			a.chooseProviderLogo(logo)
		}
	})
}

func (a *App) providerLogoDialog() {
	state := &a.modelsUI
	visible := state.logoVisibility()
	ui.Watch(visible.Get, func(open, _ bool) {
		if !open && state.logoOpen {
			a.dismissProviderLogo()
		}
	})
	revision := state.providerUpdates()
	loading := func() bool { revision.Get(); return state.logoLoading }
	busy := func() bool { return loading() || a.modelSettingsBusy() }
	a.drawSettingsDialogContent("provider-logo-dialog", func() string { return tr("Provider logo") },
		visible, 480, func() bool { return false }, func() string { revision.Get(); return state.logoError }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
				for _, brand := range providerlogo.Brands() {
					controlProviderLogoChoice(brand.Name, a.runtimeUI.provider.Logo == brand.ID).Key("provider-logo:" + brand.ID).
						Disabled(busy).
						Children(func() {
							providerLogo(brand.ID, 20)
						}).OnClick(func() { a.chooseProviderLogo(brand.ID) })
				}
			})
			ui.Show(loading, func() {
				ui.Text(tr("Fetching website logo…")).Key("provider-logo-loading").Style(s.Width(s.Fill))
			})
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
				secondaryButton(tr("Fetch from website")).Key("provider-logo-fetch").
					Disabled(func() bool { return !a.canFetchProviderLogo() }).
					OnClick(a.fetchProviderLogo)
				textButton(tr("Use default icon")).Key("provider-logo-default").
					Disabled(busy).OnClick(func() { a.chooseProviderLogo("") })
				textButton(tr("Cancel")).Key("provider-logo-cancel").OnClick(a.dismissProviderLogo)
			})
		})
}
