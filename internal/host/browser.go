package host

import "gcode/internal/browser"

type browserBinding struct{ controller browser.Controller }

// BindBrowser follows the local desktop projection. A detach from an old
// window must not disconnect a newer projection of this host.
func (e *Host) BindBrowser(c browser.Controller) func() {
	b := &browserBinding{controller: c}
	e.mu.Lock()
	if e.browser.Swap(b) != nil {
		e.detachBrowserLocked()
	}
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.browser.CompareAndSwap(b, nil) {
			e.detachBrowserLocked()
		}
	}
}

func (e *Host) Browser() browser.Controller {
	if b := e.browser.Load(); b != nil {
		return b.controller
	}
	return nil
}

func (e *Host) HasBrowserSession(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.closed && id != "" && e.state.SessionIndex(id) >= 0
}
