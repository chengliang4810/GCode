package workbench

import (
	"context"
	"errors"
	"strings"
	"time"

	web "gcode/internal/browser"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (b *browser) startLoad() {
	b.stopTranslation()
	b.data.Loading = true
	if b.loaded == nil {
		b.document++
		if b.document == 1 {
			b.document = uint64(time.Now().UnixMicro())
		}
		b.loaded = make(chan struct{})
	}
}

func (b *browser) finishLoad() {
	b.data.Loading = false
	if b.loaded != nil {
		close(b.loaded)
		b.loaded = nil
	}
}

func (b *browser) setPaused(pause bool) {
	if !b.automated || b.paused == pause && b.agentCtx != nil {
		return
	}
	if b.cancelAgent != nil {
		b.cancelAgent()
	}
	b.paused = pause
	if !pause {
		b.agentCtx, b.cancelAgent = context.WithCancel(context.Background())
	}
	b.changed()
}

func (s *State) browserShareItem(b *browser, item func(key, label string, run func())) {
	if s.Host != "" || b.owner == "" || b.owner != s.scopeID || b.file != "" || b.environment != "" || b.remote || b.automated {
		return
	}
	label := "Share tab with authorized devices"
	if b.shared {
		label = "Stop sharing tab"
	}
	item("share", label, func() {
		if b.shared {
			b.stopSharing()
			return
		}
		b.stopTranslation()
		b.shareCtx, b.cancelShare = context.WithCancel(s.ctx)
		b.shared = true
		b.changed()
	})
}

func (b *browser) stopSharing() {
	if !b.shared {
		return
	}
	b.shared = false
	b.cancelShare()
	b.shareCtx, b.cancelShare = nil, nil
	b.changed()
}

func (s *State) browserPageOptions(b *browser) (mygo.PageOptions, error) {
	opts := mygo.PageOptions{
		Untrusted: true, SwipeNavigation: true, PinchZoom: true, PictureInPicture: true,
	}
	switch {
	case b.file != "" || b.automated || b.remote:
		if b.session == nil {
			b.session = mygo.NewEphemeralSession()
		}
		if b.automated || b.remote {
			opts.BackgroundThrottling = mygo.ThrottlingOff
		}
	default:
		var err error
		b.session, err = s.browserSession(b)
		if err != nil {
			return opts, err
		}
	}
	opts.Session = b.session
	return opts, nil
}

func (s *State) bindBrowserPage(b *browser) {
	view := b.view
	p := view.Page()
	live := func() bool { return !s.closed.Load() && s.browsers[b.data.ID] == b && b.view == view }
	if !b.automated && !b.remote {
		s.bindBrowserDownloads(b)
		s.bindBrowserReferences(b)
	}
	b.off = append(b.off, p.OnFileChooser(func(fc *mygo.FileChooser) {
		if !live() || b.automated || b.remote || b.shared {
			fc.Cancel()
		}
	}), p.OnConsoleMessage(func(msg mygo.ConsoleMessage) {
		if !live() {
			return
		}
		if len(b.console) == 100 {
			b.console = b.console[1:]
		}
		b.console = append(b.console, string(msg.Level)+"  "+msg.Text)
	}), p.OnRenderProcessGone(func(reason string) {
		s.win.Update(func() {
			if !live() {
				return
			}
			b.dropView()
			if b.crashed || b.file != "" || b.data.URL == "" {
				b.data.Error = "Web page closed unexpectedly — " + reason
			} else {
				b.crashed = true
				s.createBrowserView(b)
			}
			b.changed()
		})
	}))
	p.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		address, err := NormalizeURL(req.URL)
		if err != nil || !req.UserInitiated || b.file != "" {
			return nil
		}
		s.win.Update(func() {
			if !live() {
				return
			}
			switch {
			case b.automated:
				if !b.pinned {
					s.loadAddress(b, address, false)
					b.changed()
				}
			case b.remote:
				s.openControlledPage(web.Target{SessionID: b.owner}, address)
			case b.owner == s.scopeID || s.Host != "":
				s.openBrowserIn(address, b.environment)
			}
		})
		return nil
	})
}

func (s *State) navigatePage(b *browser, action web.Navigation) error {
	if b.view == nil {
		return web.ErrTab
	}
	p := b.view.Page()
	b.stopAnnotation()
	switch action {
	case web.Back, web.Forward:
		if action == web.Back && !p.CanGoBack() {
			return errors.New("no previous page")
		}
		if action == web.Forward && !p.CanGoForward() {
			return errors.New("no next page")
		}
		// WebView2 starts the navigation asynchronously. A caller can otherwise
		// observe the old document before IsLoading changes.
		b.data.Error = ""
		b.startLoad()
		s.watchBrowserHistory(b)
		if action == web.Back {
			p.GoBack()
		} else {
			p.GoForward()
		}
	case web.Reload:
		b.data.Error = ""
		b.startLoad()
		p.Reload()
	case web.Stop:
		p.Stop()
		b.finishLoad()
	default:
		return errors.New("unsupported browser navigation")
	}
	b.changed()
	return nil
}

// Same-document history traversals can complete without any load event,
// including when the tab has no mounted address bar. A history entry can
// also keep the exact same URL and change only the document's state.
func (s *State) watchBrowserHistory(b *browser) {
	view, loading := b.view, b.loaded
	page := view.Page()
	before, back, forward := page.URL(), page.CanGoBack(), page.CanGoForward()
	deadline := time.Now().Add(2 * time.Second)
	var check func()
	check = func() {
		if s.closed.Load() || b.view != view || b.loaded != loading {
			return
		}
		if page.IsLoading() {
			// A same-document traversal can briefly report loading without a finish event.
			if time.Now().Before(deadline) {
				ui.Current().After(50*time.Millisecond, check)
			}
			return
		}
		if page.URL() == before && page.CanGoBack() == back && page.CanGoForward() == forward && time.Now().Before(deadline) {
			ui.Current().After(50*time.Millisecond, check)
			return
		}
		s.browserLoaded(b)
		b.changed()
	}
	ui.Current().After(50*time.Millisecond, check)
}

func (b *browser) tab(active bool) web.Tab {
	return web.Tab{
		Revision: b.document,
		ID:       b.data.ID, URL: b.data.URL, Title: strings.TrimSpace(b.data.Title),
		CanGoBack: b.data.CanGoBack, CanGoForward: b.data.CanGoForward, Error: b.data.Error,
		Active: active, Loading: b.data.Loading, Automated: b.automated, Paused: b.paused, Pinned: b.pinned,
	}
}
