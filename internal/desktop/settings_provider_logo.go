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

func (a *App) fetchProviderLogo() {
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
			defer current.refreshProviders()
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
					// TODO(mygo 1.0): controlProviderLogoChoice no longer takes a context: give the key to the element it makes with .Key
					controlProviderLogoChoice(brand.Name, a.runtimeUI.provider.Logo == brand.ID).
						Disabled(busy).
						Children(func() {
							providerLogo(brand.ID, 20)
						}).OnClick(func() { a.chooseProviderLogo(brand.ID) })
				}
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			ui.Show(loading, func() {
				ui.Text(tr("Fetching website logo…")).Key("provider-logo-loading").Style(s.Width(s.Fill))
			})
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
				// TODO(mygo 1.0): secondaryButton no longer takes a context: give the key to the element it makes with .Key
				secondaryButton(tr("Fetch from website")).
					Disabled(func() bool { return busy() || strings.TrimSpace(a.runtimeUI.provider.BaseURL) == "" }).
					OnClick(a.fetchProviderLogo)
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Use default icon")).
					Disabled(busy).OnClick(func() { a.chooseProviderLogo("") })
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Cancel")).OnClick(a.dismissProviderLogo)
			})
		})
}
