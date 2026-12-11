package desktop

import (
	"context"
	"fmt"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type cloudSettingsPageState struct {
	active        bool
	waitingStatus bool
	generation    uint64
	busy          string
	error         string
	cancel        context.CancelFunc
}

func (a *App) cloudSettingsVisible() bool {
	return !a.closed && a.route == "settings" && a.section == "Cloud" && a.state.Capabilities.Cloud && a.state.User.SignedIn
}

// The source mounts Cloud once per visit, revalidates its status, and drops
// its pending page work on leaving. Rebuilds and re-picking Cloud keep it.
func (a *App) syncCloudSettingsPage() {
	page := &a.cloudPage
	if !a.cloudSettingsVisible() {
		if page.active {
			if page.cancel != nil {
				page.cancel()
			}
			*page = cloudSettingsPageState{generation: page.generation + 1}
		}
		return
	}
	if page.active {
		a.continueCloudSettingsLoad()
		return
	}
	page.active = true
	page.generation++
	a.runCloudSettingsCommand("cloud.refresh")
}

func (a *App) runCloudSettingsCommand(kind string) {
	page := &a.cloudPage
	if !a.cloudSettingsVisible() || !page.active || page.busy != "" {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	page.cancel = cancel
	page.busy, page.error = kind, ""
	a.refreshCloudPage()
	page.waitingStatus = false
	generation := page.generation
	sessionScope, sessionGeneration := a.captureSessionScope()
	service := a.service
	command := contracts.Command{Kind: kind}
	finish := func(snapshot contracts.Snapshot, err error) {
		defer cancel()
		if a.closed || ctx.Err() != nil || !a.cloudSettingsVisible() || !a.cloudPage.active || a.cloudPage.generation != generation || !a.sessionGenerationCurrent(sessionGeneration, sessionScope) {
			return
		}
		page.busy, page.cancel = "", nil
		defer a.refreshCloudPage()
		if err != nil {
			if kind == "cloud.refresh" {
				page.error = "Couldn't check Cloud: " + err.Error()
			} else {
				page.error = fmt.Sprintf("Turning on Cloud failed: %v", err)
			}
			return
		}
		a.apply(snapshot)
		if !a.cloudSettingsVisible() {
			a.syncCloudSettingsPage()
			return
		}
		// Only the page's status read may start automatic enablement. An
		// unexpected successful Enable reply that is still Off must settle
		// this attempt rather than recursively issuing another mutation.
		if kind == "cloud.refresh" {
			page.waitingStatus = true
			a.continueCloudSettingsLoad()
		}
	}
	if a.win == nil {
		snapshot, err := cloudSettingsRequest(ctx, service, command, sessionScope...)
		// TODO(mygo 1.0): finish reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		finish(snapshot, err)
		return
	}
	win := a.win
	go func() {
		snapshot, err := cloudSettingsRequest(ctx, service, command, sessionScope...)
		if ctx.Err() != nil {
			cancel()
			return
		}
		win.Update(func() {
			// TODO(mygo 1.0): finish reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			finish(snapshot, err)
		})
	}()
}

// A typed status read may still be loading. Follow that read to its first
// ready/error result; a failed action never arms this continuation again.
func (a *App) continueCloudSettingsLoad() {
	page := &a.cloudPage
	if !page.waitingStatus || page.busy != "" {
		return
	}
	status := a.state.Integrations.Cloud
	if status.LoadState == contracts.LoadLoading {
		return
	}
	page.waitingStatus = false
	if status.LoadState == contracts.LoadReady && status.Available && status.State == "off" {
		a.runCloudSettingsCommand("cloud.enable")
	}
}

func cloudSettingsRequest(ctx context.Context, service contracts.Service, command contracts.Command, sessionIDs ...string) (contracts.Snapshot, error) {
	if err := service.Execute(ctx, command); err != nil {
		return contracts.Snapshot{}, err
	}
	return service.Snapshot(ctx, sessionIDs...)
}

func (a *App) cloudSettingsError(message, kind string) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(10), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(message)).Style(s.Grow(1), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
		textButton(tr("Retry")).Disabled(a.cloudPage.busy != "").OnClick(func() { a.runCloudSettingsCommand(kind) })
	})
}
