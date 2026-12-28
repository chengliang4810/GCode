package desktop

import (
	"context"

	"github.com/egoist/mygo/ui"
)

// DeviceLinks is supplied when the active settings belong to a different host.
type DeviceLinks interface {
	OpenLinksExternally() bool
	SetOpenLinksExternally(context.Context, bool) error
}

func (a *App) openLinksExternally() bool {
	if a.deviceLinks != nil {
		return a.localLinkExternal.Peek()
	}
	return a.state.Settings.General.OpenLinksExternally
}

func (a *App) webLinkPreferenceSwitch() {
	const label = "Open web links in the default browser"
	if a.deviceLinks == nil {
		a.settingsToggle(label, &a.state.Settings.General.OpenLinksExternally)
		return
	}
	ui.DynamicOn(a.localLinkExternal.Get, func(external bool) {
		a.controlSwitch(&external, tr("Toggle ")+tr(label), false, a.setOpenLinksExternally).Key(label)
	})
}

func (a *App) setOpenLinksExternally(external bool) {
	if a.openLinksExternally() == external {
		return
	}
	if a.deviceLinks == nil {
		a.state.Settings.General.OpenLinksExternally = external
		a.saveSettings()
		return
	}
	a.localLinkExternal.Set(external)
	a.saveLocalLinkPreference()
}

func (a *App) saveLocalLinkPreference() {
	if a.localLinkSaving {
		return
	}
	a.localLinkSaving = true
	external := a.localLinkExternal.Peek()
	a.backgroundTask(func() func() {
		err := a.deviceLinks.SetOpenLinksExternally(a.ctx, external)
		return func() {
			a.localLinkSaving = false
			if a.localLinkExternal.Peek() != external {
				a.saveLocalLinkPreference()
				return
			}
			if err != nil {
				a.localLinkExternal.Set(a.deviceLinks.OpenLinksExternally())
				a.notification(toastError, a.serviceError(err))
			}
		}
	})
}
