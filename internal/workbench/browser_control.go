package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	web "gcode/internal/browser"

	"github.com/egoist/mygo"
)

type browserController struct {
	state *State
	valid func(string) bool
}

// BrowserController marshals short tab operations onto this window's UI thread.
// Page scripts, navigation waits and frame encoding run outside it.
func (s *State) BrowserController(valid func(string) bool) web.Controller {
	return &browserController{state: s, valid: valid}
}

func onBrowserUI[T any](ctx context.Context, c *browserController, session string, fn func(*State) (T, error)) (T, error) {
	var zero T
	s := c.state
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if s.win == nil || s.closed.Load() {
		return zero, web.ErrUnavailable
	}
	if session == "" || !c.valid(session) {
		return zero, web.ErrTab
	}
	type reply struct {
		value T
		err   error
	}
	result := make(chan reply, 1)
	s.win.Update(func() {
		if s.closed.Load() || ctx.Err() != nil {
			return
		}
		v, err := fn(s)
		result <- reply{v, err}
	})
	select {
	case r := <-result:
		return r.value, r.err
	case <-s.ctx.Done():
		return zero, web.ErrUnavailable
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

func (s *State) browserScope(session string) ([]surface, int) {
	if session == s.scopeID {
		return s.tabs, s.active
	}
	scope := s.scopes[session]
	return scope.tabs, scope.active
}

func (s *State) availableBrowser(t surface, session string) *browser {
	if t.kind != "browser" {
		return nil
	}
	b := s.browsers[t.id]
	if b == nil || b.file != "" || b.environment != "" || b.owner != session {
		return nil
	}
	if b.remote || b.automated || b.shared {
		return b
	}
	return nil
}

func (s *State) targetBrowser(t web.Target) (*browser, error) {
	tabs, _ := s.browserScope(t.SessionID)
	for _, tab := range tabs {
		if t.TabID != tab.id && (!t.Automated || t.TabID != "") {
			continue
		}
		b := s.availableBrowser(tab, t.SessionID)
		if b == nil || t.Automated && !b.automated {
			continue
		}
		if t.Automated && b.paused {
			return nil, web.ErrTakenOver
		}
		return b, nil
	}
	return nil, web.ErrTab
}

func (s *State) browserInfo(b *browser) web.Tab {
	tabs, active := s.browserScope(b.owner)
	return b.tab(active >= 0 && active < len(tabs) && tabs[active].kind == "browser" && tabs[active].id == b.data.ID)
}

func (c *browserController) Tabs(ctx context.Context, session string) ([]web.Tab, error) {
	return onBrowserUI(ctx, c, session, func(s *State) ([]web.Tab, error) {
		tabs, active := s.browserScope(session)
		out := make([]web.Tab, 0)
		for i, t := range tabs {
			if b := s.availableBrowser(t, session); b != nil {
				s.refreshPageURL(b)
				out = append(out, b.tab(i == active))
			}
		}
		return out, nil
	})
}

func (s *State) openControlledPage(t web.Target, address string) (*browser, error) {
	tabs, _ := s.browserScope(t.SessionID)
	if len(tabs) >= 64 {
		return nil, errors.New("close unused tabs in this conversation first")
	}
	id := s.browserTabID("")
	b := newBrowser(id, address)
	b.automated, b.remote = t.Automated, !t.Automated
	b.owner, b.focusBody = t.SessionID, false
	if b.automated {
		b.setPaused(false)
	} else {
		for _, tab := range tabs {
			if other := s.availableBrowser(tab, t.SessionID); other != nil && other.remote {
				b.session = other.session
				break
			}
		}
	}
	s.browsers[id] = b
	tab := surface{"browser", id, b.data.Title}
	switch {
	case t.SessionID != s.scopeID:
		scope := s.scopes[t.SessionID]
		scope.tabs = append(scope.tabs, tab)
		if !b.automated || len(tabs) == 0 {
			scope.active = len(tabs)
		}
		s.scopes[t.SessionID] = scope
	case b.automated && len(tabs) > 0:
		// Preserve the user's selected page, document or terminal.
		s.tabs = append(s.tabs, tab)
		s.refreshTabs()
	default:
		s.choose(tab.kind, tab.id, tab.title)
	}
	s.createBrowserView(b)
	return b, nil
}

func (c *browserController) Open(ctx context.Context, t web.Target, address string) (web.Tab, error) {
	address, err := NormalizeURL(address)
	if err != nil {
		return web.Tab{}, err
	}
	tab, err := onBrowserUI(ctx, c, t.SessionID, func(s *State) (web.Tab, error) {
		b, err := s.targetBrowser(t)
		switch {
		case err == web.ErrTab && t.TabID == "":
			b, err = s.openControlledPage(t, address)
			if err != nil {
				return web.Tab{}, err
			}
		case err != nil:
			return web.Tab{}, err
		case b.pinned:
			return web.Tab{}, web.ErrPinned
		default:
			if !t.Automated {
				b.setPaused(true)
			}
			s.loadAddress(b, address, false)
			b.changed()
		}
		return s.browserInfo(b), nil
	})
	return c.afterNavigation(ctx, t, tab, err)
}

func (c *browserController) afterNavigation(ctx context.Context, t web.Target, tab web.Tab, err error) (web.Tab, error) {
	if err != nil || !t.Automated {
		return tab, err
	}
	if tab.Error != "" {
		return tab, errors.New(tab.Error)
	}
	t.TabID = tab.ID
	page, err := c.readyPage(ctx, t, nil)
	if err != nil {
		return web.Tab{}, err
	}
	// WebKit can deliver the title callback after the load completion callback.
	titleCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if title, err := page.run(titleCtx, "document.title"); err == nil && title != "" {
		page.tab.Title = title
	}
	if page.grant.Err() != nil {
		return web.Tab{}, web.ErrTakenOver
	}
	return page.tab, ctx.Err()
}

func (c *browserController) Select(ctx context.Context, t web.Target) (web.Tab, error) {
	return onBrowserUI(ctx, c, t.SessionID, func(s *State) (web.Tab, error) {
		b, err := s.targetBrowser(t)
		if err != nil {
			return web.Tab{}, err
		}
		if t.SessionID == s.scopeID {
			s.choose("browser", b.data.ID, b.data.Title)
		} else {
			scope := s.scopes[t.SessionID]
			scope.active = slices.IndexFunc(scope.tabs, func(x surface) bool { return x.kind == "browser" && x.id == b.data.ID })
			s.scopes[t.SessionID] = scope
		}
		return b.tab(true), nil
	})
}

func (s *State) removeControlledPage(b *browser) {
	if b.owner == s.scopeID {
		s.closeTab(s.tabIndex("browser", b.data.ID))
		return
	}
	scope := s.scopes[b.owner]
	idx := slices.IndexFunc(scope.tabs, func(t surface) bool { return t.kind == "browser" && t.id == b.data.ID })
	if idx < 0 {
		return
	}
	if s.canRememberBrowser(b) {
		scope.closedBrowsers = append(scope.closedBrowsers, b.page())
		if len(scope.closedBrowsers) > maxClosedBrowsers {
			scope.closedBrowsers = scope.closedBrowsers[1:]
		}
	}
	s.releaseBrowser(b)
	scope.tabs = slices.Delete(scope.tabs, idx, idx+1)
	if idx < scope.active || scope.active == len(scope.tabs) {
		scope.active = max(0, scope.active-1)
	}
	s.scopes[b.owner] = scope
	s.saveBrowserOwner(b)
}

func (c *browserController) Close(ctx context.Context, t web.Target) error {
	_, err := onBrowserUI(ctx, c, t.SessionID, func(s *State) (struct{}, error) {
		b, err := s.targetBrowser(t)
		if err != nil {
			return struct{}{}, err
		}
		if b.pinned {
			return struct{}{}, web.ErrPinned
		}
		s.removeControlledPage(b)
		return struct{}{}, nil
	})
	return err
}

func (c *browserController) Navigate(ctx context.Context, t web.Target, action web.Navigation) (web.Tab, error) {
	tab, err := onBrowserUI(ctx, c, t.SessionID, func(s *State) (web.Tab, error) {
		b, err := s.targetBrowser(t)
		if err != nil {
			return web.Tab{}, err
		}
		switch action {
		case web.TakeOver, web.Release:
			if t.Automated || !b.automated {
				return web.Tab{}, web.ErrTab
			}
			b.setPaused(action == web.TakeOver)
		case web.Back, web.Forward, web.Reload, web.Stop:
			s.touchBrowser(b)
			if !t.Automated {
				b.setPaused(true)
			}
			if action == web.Reload && b.view == nil {
				s.createBrowserView(b)
				b.changed()
			} else if err := s.navigatePage(b, action); err != nil {
				return web.Tab{}, err
			}
		default:
			return web.Tab{}, errors.New("unknown browser navigation")
		}
		return s.browserInfo(b), nil
	})
	return c.afterNavigation(ctx, t, tab, err)
}

func (c *browserController) Console(ctx context.Context, t web.Target) (string, error) {
	return onBrowserUI(ctx, c, t.SessionID, func(s *State) (string, error) {
		b, err := s.targetBrowser(t)
		if err != nil {
			return "", err
		}
		return strings.Join(b.console, "\n"), nil
	})
}

type livePage struct {
	tab     web.Tab
	view    *mygo.WebView
	scripts *scriptQueue
	loaded  <-chan struct{}
	grant   context.Context
}

func (c *browserController) readyPage(ctx context.Context, t web.Target, input *web.Input) (livePage, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for {
		p, err := onBrowserUI(ctx, c, t.SessionID, func(s *State) (livePage, error) {
			b, err := s.targetBrowser(t)
			if err != nil {
				return livePage{}, err
			}
			if b.data.Error != "" {
				return livePage{}, errors.New(b.data.Error)
			}
			if b.view == nil || b.scripts == nil {
				return livePage{}, web.ErrTab
			}
			s.touchBrowser(b)
			s.refreshPageURL(b)
			if input != nil && !t.Automated {
				if b.loaded != nil || input.Revision == 0 || input.Revision != b.document {
					return livePage{}, web.ErrPageChanged
				}
				b.setPaused(true)
			}
			grant := b.scripts.ctx
			if t.Automated {
				grant = b.agentCtx
			} else if b.shared {
				grant = b.shareCtx
			}
			return livePage{s.browserInfo(b), b.view, b.scripts, b.loaded, grant}, nil
		})
		if err != nil || p.loaded == nil {
			return p, err
		}
		t.TabID = p.tab.ID
		select {
		case <-ctx.Done():
			return livePage{}, ctx.Err()
		case <-p.scripts.ctx.Done():
			return livePage{}, web.ErrTab
		case <-p.grant.Done():
			return livePage{}, web.ErrTakenOver
		case <-p.loaded:
		}
	}
}
