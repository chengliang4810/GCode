package desktop

import (
	"regexp"
	"time"

	"gcode/internal/browser"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// Keep a pasted extension invitation out of every conversation composer.
var chromeInvitation = regexp.MustCompile(`GCODE1:[1-9][0-9]{0,4}:[A-Za-z0-9_-]{43}`)

type browserActivity uint8

const (
	browserIdle browserActivity = iota
	browserSelecting
	browserInviting
	browserExporting
)

type agentBrowserUI struct {
	open       *ui.Signal[bool]
	status     *ui.Signal[browser.EngineStatus]
	activity   *ui.Signal[browserActivity]
	installing *ui.Signal[bool]
	failure    *ui.Signal[string]
	session    string
	epoch      uint64
}

func (a *App) localBrowserManager() browser.Manager {
	if a.closed || !a.localResourceHost() || a.runtimeUI.connection.ActiveURL != "" {
		return nil
	}
	manager, _ := a.service.(browser.Manager)
	return manager
}

func (a *App) agentBrowserAvailable() bool {
	a.connectionUpdates().Get()
	return a.localBrowserManager() != nil
}

func (a *App) openAgentBrowser() {
	d, manager := &a.agentBrowser, a.localBrowserManager()
	if manager == nil || d.open == nil || d.open.Peek() {
		return
	}
	d.session = ""
	if a.route == "chat" {
		d.session = a.sessionID
	}
	d.epoch++
	d.status.Set(manager.BrowserStatus(d.session))
	d.failure.Set("")
	d.open.Set(true)
}

func (a *App) browserDialogManager() browser.Manager {
	d := &a.agentBrowser
	if !d.open.Peek() || (d.session != "" && (a.route != "chat" || a.sessionID != d.session)) {
		return nil
	}
	return a.localBrowserManager()
}

func (a *App) watchAgentBrowser() {
	d := &a.agentBrowser
	ui.Watch(a.activeSessionSignal().Get, func(_, previous string) {
		d.open.Set(false)
		// An unused clipboard code must not authorize a chat the user has left.
		// An established grant remains scoped to its original conversation.
		manager := a.localBrowserManager()
		if previous != "" && manager != nil && manager.BrowserStatus(previous).Pending {
			if err := manager.SelectBrowser(previous, browser.Automatic); err != nil {
				a.notification(toastError, "Could not cancel the previous conversation’s Chrome invitation. Do not use the copied code.")
			}
		}
	})
	ui.Watch(a.routeSignal().Get, func(_, _ string) { d.open.Set(false) })
	ui.Watch(a.agentBrowserAvailable, func(available, _ bool) {
		if !available {
			d.open.Set(false)
		}
	})
	ui.Watch(d.open.Get, func(open, _ bool) {
		if !open {
			d.epoch++
			d.session = ""
			d.failure.Set("")
			d.status.Set(browser.EngineStatus{})
		}
	})
	ui.Show(d.open.Get, func() {
		var cancel func()
		var poll func()
		poll = func() {
			manager := a.browserDialogManager()
			if manager == nil {
				d.open.Set(false)
				return
			}
			d.status.Set(manager.BrowserStatus(d.session))
			cancel = ui.Current().After(time.Second, poll)
		}
		cancel = ui.Current().After(time.Second, poll)
		ui.OnCleanup(func() { cancel() })
	})
}

func (d *agentBrowserUI) busy() bool { return d.activity.Get() != browserIdle }

func (a *App) startBrowserAction(action browserActivity) browser.Manager {
	d, manager := &a.agentBrowser, a.browserDialogManager()
	if manager == nil || d.activity.Peek() != browserIdle {
		return nil
	}
	status := manager.BrowserStatus(d.session)
	d.status.Set(status)
	if action != browserExporting {
		if d.session == "" || !status.CanSelect || action == browserInviting && (status.Pending || status.ChromeOrigin != "") {
			return nil
		}
	}
	d.failure.Set("")
	d.activity.Set(action)
	return manager
}

func (a *App) finishBrowserAction(epoch uint64, failure string) {
	a.agentBrowser.activity.Set(browserIdle)
	a.refreshBrowserDialog(epoch, failure)
}

func (a *App) refreshBrowserDialog(epoch uint64, failure string) {
	d := &a.agentBrowser
	if manager := a.browserDialogManager(); manager != nil {
		d.status.Set(manager.BrowserStatus(d.session))
		if epoch == d.epoch && failure != "" {
			d.failure.Set(failure)
		}
	}
}

func (a *App) selectAgentBrowser(engine browser.Engine) {
	status := a.agentBrowser.status.Peek()
	if engine == browser.Chrome || engine == status.Selected || engine == browser.Isolated && (!status.Installed || status.NeedsChrome) {
		return
	}
	manager := a.startBrowserAction(browserSelecting)
	if manager == nil {
		return
	}
	id, epoch := a.agentBrowser.session, a.agentBrowser.epoch
	a.backgroundTask(func() func() {
		err := manager.SelectBrowser(id, engine)
		return func() {
			failure := ""
			if err != nil {
				failure = a.t("Could not switch browsers. Check the conversation and installation.")
			}
			a.finishBrowserAction(epoch, failure)
		}
	})
}

func (a *App) inviteAgentChrome() {
	manager := a.startBrowserAction(browserInviting)
	if manager == nil {
		return
	}
	d := &a.agentBrowser
	id, epoch := d.session, d.epoch
	a.backgroundTask(func() func() {
		code, err := manager.InviteChrome(id)
		return func() {
			if err != nil {
				a.finishBrowserAction(epoch, a.t("Could not create a Chrome invitation. Try again."))
				return
			}
			a.copyChromeInvitation(manager, id, epoch, code)
		}
	})
}

func (a *App) copyChromeInvitation(manager browser.Manager, id string, epoch uint64, code string) {
	// The invitation belongs to this opening of the dialog, even after returning to the same chat.
	d := &a.agentBrowser
	if code == "" || epoch != d.epoch || d.session != id || a.browserDialogManager() == nil {
		a.cancelUncopiedInvitation(manager, id, epoch)
		return
	}
	status := manager.BrowserStatus(id)
	if !status.CanSelect || !status.Pending {
		a.finishBrowserAction(epoch, a.t("The invitation is no longer valid. Try again."))
		return
	}
	done := func(err error) {
		if err != nil {
			a.cancelUncopiedInvitation(manager, id, epoch)
			return
		}
		a.finishBrowserAction(epoch, "")
	}
	if a.win != nil {
		done(mygo.Clipboard.Write(transfer.TextData(code), mygo.ClipboardOptions{Concealed: true}))
	} else {
		ui.Current().WriteClipboardThen(code, done)
	}
}

func (a *App) cancelUncopiedInvitation(manager browser.Manager, id string, epoch uint64) {
	a.backgroundTask(func() func() {
		var err error
		if manager.BrowserStatus(id).Pending {
			err = manager.SelectBrowser(id, browser.Automatic)
		}
		return func() {
			failure := a.t("Copy failed. The invitation was canceled.")
			if err != nil {
				failure = a.t("Copy failed. Cancel the pending invitation before trying again.")
			}
			a.finishBrowserAction(epoch, failure)
		}
	})
}

func (a *App) installAgentBrowser() {
	d, manager := &a.agentBrowser, a.browserDialogManager()
	if manager == nil || d.installing.Peek() || manager.BrowserStatus(d.session).Installed {
		return
	}
	// A download must not block immediate revocation of an active Chrome tab.
	d.installing.Set(true)
	d.failure.Set("")
	ctx, epoch := a.ctx, d.epoch
	a.backgroundTask(func() func() {
		err := manager.InstallBrowser(ctx)
		return func() {
			failure := ""
			if err != nil {
				failure = a.t("PinchTab installation failed. Check the network and directory permissions, then try again.")
			}
			d.installing.Set(false)
			a.refreshBrowserDialog(epoch, failure)
		}
	})
}

func (a *App) exportAgentChrome() {
	manager := a.startBrowserAction(browserExporting)
	if manager == nil {
		return
	}
	ctx, epoch, native := a.ctx, a.agentBrowser.epoch, a.win != nil
	a.backgroundTask(func() func() {
		path, err := manager.ExportChromeExtension()
		var openErr error
		if err == nil && native && ctx.Err() == nil {
			openErr = mygo.Shell.OpenPath(path)
		}
		return func() {
			failure := ""
			if err != nil {
				failure = a.t("Could not export the Chrome extension. Check the directory permissions.")
			} else if openErr != nil {
				failure = a.t("Open this extension folder manually") + "  " + path
			}
			a.finishBrowserAction(epoch, failure)
		}
	})
}
