package host

import (
	"context"
	"errors"
	"log"
	"os"

	"gcode/internal/browser"
	"gcode/internal/browser/chrometab"
	"gcode/internal/browser/extension"
	"gcode/internal/browser/pinchinstall"
	"gcode/internal/browser/pinchtab"
)

var _ browser.Manager = (*Host)(nil)

// Local choices and grants never enter the journal, remote projection or tool
// arguments. Host.mu serializes changes with starting and retiring sessions.
type browserEngines struct {
	chrome      *chrometab.Bridge
	isolated    *pinchtab.Engine
	needsChrome bool
	selected    map[string]browser.Engine
	active      map[string]*browserPage
}

type browserPage struct {
	engine browser.Engine
	driver browser.Automation
	ctx    context.Context
	cancel context.CancelFunc
}

type browserRoute struct {
	*browserPage
	target  browser.Target
	managed bool
}

func (b *browserEngines) init(directory string) {
	b.chrome = chrometab.New(extension.ID)
	b.selected = make(map[string]browser.Engine)
	b.active = make(map[string]*browserPage)
	if path, err := pinchinstall.Locate(directory); err == nil {
		b.configureIsolated(path)
	} else if os.Getenv("GCODE_PINCHTAB") != "" || !errors.Is(err, os.ErrNotExist) {
		log.Printf("PinchTab unavailable: %v", err)
	}
}

func (b *browserEngines) configureIsolated(path string) {
	chrome, err := pinchtab.FindChrome(os.Getenv("GCODE_CHROME"))
	b.needsChrome = err != nil
	if err == nil {
		b.isolated = pinchtab.New(path, chrome)
	}
}

func (e *Host) InstallBrowser(ctx context.Context) error {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return err
	}
	if e.engines.isolated != nil {
		e.mu.Unlock()
		return nil
	}
	e.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(e.background, cancel)
	defer stop()
	path, err := pinchinstall.Ensure(ctx, e.storage.ConfigDirectory())
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if e.engines.isolated == nil {
		e.engines.configureIsolated(path)
	}
	return nil
}

func (e *Host) ExportChromeExtension() (string, error) {
	return extension.Export(e.storage.ConfigDirectory())
}

func (e *Host) managedBrowserLocked(id string) bool {
	if agent, _, board := e.workRoleLocked(id); agent != "" || board {
		return true
	}
	return e.automatedBrowserLocked(id)
}

func (e *Host) automatedBrowserLocked(id string) bool {
	if run := e.runs[id]; run != nil && (run.Subagent != nil || run.AutomationID != "") {
		return true
	}
	// The scheduler assigns LastSessionID before accepting its first turn.
	for _, job := range e.state.Automations {
		if job.LastSessionID == id {
			return true
		}
	}
	return false
}

func (e *Host) canSelectBrowserLocked(id string) bool {
	if id == "" || e.closed || e.Browser() == nil {
		return false
	}
	i := e.state.SessionIndex(id)
	return i >= 0 && !e.state.Sessions[i].Archived && !e.state.Sessions[i].ManagedExecution() && !e.managedBrowserLocked(id)
}

func (e *Host) browserEngineLocked(id string, managed bool) browser.Engine {
	if selected := e.engines.selected[id]; !managed && selected != browser.Automatic {
		return selected
	}
	if (managed || e.Browser() == nil) && e.engines.isolated != nil {
		return browser.Isolated
	}
	if e.Browser() != nil {
		return browser.Embedded
	}
	return browser.Automatic
}

func (e *Host) BrowserStatus(id string) browser.EngineStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	status := browser.EngineStatus{
		Selected: e.engines.selected[id], Version: pinchinstall.Version,
		Installed: e.engines.isolated != nil || e.engines.needsChrome, NeedsChrome: e.engines.needsChrome,
		CanSelect: e.canSelectBrowserLocked(id),
	}
	if i := e.state.SessionIndex(id); i >= 0 && !e.state.Sessions[i].Archived {
		status.Effective = e.browserEngineLocked(id, e.state.Sessions[i].ManagedExecution() || e.managedBrowserLocked(id))
	}
	if status.Selected == browser.Chrome {
		status.ChromeOrigin, status.Pending = e.engines.chrome.Status(id)
	}
	return status
}

func (e *Host) SelectBrowser(id string, engine browser.Engine) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.canSelectBrowserLocked(id) {
		return browser.ErrUnavailable
	}
	switch engine {
	case browser.Automatic, browser.Embedded:
	case browser.Isolated:
		if e.engines.isolated == nil {
			return browser.ErrUnavailable
		}
	default:
		return browser.ErrUnsupported
	}
	if e.engines.selected[id] == engine {
		return nil
	}
	e.releaseBrowserLocked(id)
	if engine != browser.Automatic {
		e.engines.selected[id] = engine
	}
	return nil
}

func (e *Host) InviteChrome(id string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.canSelectBrowserLocked(id) {
		return "", browser.ErrChromeAuthorization
	}
	code, err := e.engines.chrome.Invite(id)
	if err != nil {
		return "", err
	}
	e.stopBrowserPageLocked(id)
	e.engines.selected[id] = browser.Chrome
	return code, nil
}

func (e *Host) stopBrowserPageLocked(id string) {
	if page := e.engines.active[id]; page != nil {
		delete(e.engines.active, id)
		page.cancel()
		if isolated, ok := page.driver.(*pinchtab.Engine); ok {
			e.wg.Go(isolated.Shutdown)
		}
	}
}

func (e *Host) releaseBrowserLocked(id string) {
	if e.engines.selected[id] == browser.Chrome {
		e.engines.chrome.Release(id)
	}
	delete(e.engines.selected, id)
	e.stopBrowserPageLocked(id)
}

func (e *Host) detachBrowserLocked() {
	for id, selected := range e.engines.selected {
		if selected == browser.Chrome || selected == browser.Embedded {
			e.releaseBrowserLocked(id)
		}
	}
	for id, page := range e.engines.active {
		if page.engine == browser.Embedded {
			e.releaseBrowserLocked(id)
		}
	}
}

func (e *Host) browserRouteLocked(id string, managed bool) browserRoute {
	b := &e.engines
	engine := e.browserEngineLocked(id, managed)
	if managed && b.selected[id] != browser.Automatic {
		e.releaseBrowserLocked(id)
	}
	if page := b.active[id]; page != nil && page.engine != engine {
		e.stopBrowserPageLocked(id)
	}
	route := browserRoute{target: browser.Target{SessionID: id, Automated: true}, managed: managed}
	if engine == browser.Chrome {
		route.target.Grant = b.chrome.Generation(id)
		if route.target.Grant == 0 {
			route.browserPage = &browserPage{engine: browser.Chrome}
			return route
		}
	}
	page := b.active[id]
	if page == nil {
		var driver browser.Automation
		switch engine {
		case browser.Embedded:
			driver = e.Browser()
		case browser.Isolated:
			driver = b.isolated.Fork()
		case browser.Chrome:
			driver = b.chrome
		default:
			return route
		}
		ctx, cancel := context.WithCancel(e.background)
		page = &browserPage{engine: engine, driver: driver, ctx: ctx, cancel: cancel}
		b.active[id] = page
	}
	route.browserPage = page
	return route
}

func (e *Host) finishBrowserLocked(route browserRoute) {
	if route.managed && route.browserPage != nil && route.engine == browser.Isolated &&
		e.engines.active[route.target.SessionID] == route.browserPage {
		e.stopBrowserPageLocked(route.target.SessionID)
	}
}

func (r browserRoute) check() error {
	if r.browserPage != nil && r.engine == browser.Chrome && r.target.Grant == 0 {
		return browser.ErrChromeAuthorization
	}
	if r.browserPage == nil || r.driver == nil {
		return browser.ErrUnavailable
	}
	if r.ctx.Err() != nil {
		return browser.ErrEngineChanged
	}
	if chrome, ok := r.driver.(*chrometab.Bridge); ok && chrome.Generation(r.target.SessionID) != r.target.Grant {
		return browser.ErrChromeAuthorization
	}
	return nil
}
