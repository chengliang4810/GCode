package workbench

import (
	"context"
	"errors"
	"slices"
	"time"

	web "gcode/internal/browser"

	"github.com/egoist/mygo/ui"
)

func (s *State) CanViewHostBrowser(session string) bool {
	if _, ok := s.backend.(web.Peer); !ok || session == "" {
		return false
	}
	_, err := s.linkSession(session)
	return err == nil
}

func (s *State) OpenHostBrowser(session, address string) error {
	if !s.CanViewHostBrowser(session) {
		return web.ErrUnavailable
	}
	if address != "" {
		var err error
		address, err = NormalizeURL(address)
		if err != nil {
			return err
		}
	}
	s.choose("host-browser", session, "Remote browser")
	if address != "" {
		s.peerForSession(session).open("", address)
	}
	return nil
}

// A viewer exists only while the workspace is showing this session. Closing
// it stops the read loop and leaves the actual tabs on their owner.
type peerBrowser struct {
	owner                  *State
	peer                   web.Peer
	session                string
	ctx                    context.Context
	cancel                 context.CancelFunc
	mounted                int
	cancelRead             context.CancelFunc
	stopTimer              func()
	busy                   *ui.Signal[bool]
	fresh                  *ui.Signal[bool]
	problem, address, text *ui.Signal[string]
	current                *ui.Signal[web.Tab]
	tabs                   *ui.Signal[[]web.Tab]
	image                  *ui.Signal[*ui.Bitmap]
	frameTag               string
	scroll                 web.Input
}

func (s *State) peerForSession(session string) *peerBrowser {
	if previous := s.peerViewer; previous != nil {
		if previous.session == session {
			return previous
		}
		previous.cancel()
		previous.stopReading()
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.peerViewer = &peerBrowser{
		owner: s, peer: s.backend.(web.Peer), session: session, ctx: ctx, cancel: cancel,
		busy: ui.NewSignal(false), fresh: ui.NewSignal(false), problem: ui.NewSignal(""),
		address: ui.NewSignal(""), text: ui.NewSignal(""),
		current: ui.NewSignal(web.Tab{}), tabs: ui.NewSignalFunc([]web.Tab(nil), slices.Equal[[]web.Tab]),
		image: ui.NewSignal[*ui.Bitmap](nil),
	}
	return s.peerViewer
}

func (s *State) hostBrowserView(session string) {
	if !s.CanViewHostBrowser(session) {
		ui.Text(tr("Remote browser unavailable"))
		return
	}
	v := s.peerForSession(session)
	v.mounted++
	c := ui.Current()
	ui.OnCleanup(func() {
		v.mounted--
		if v.mounted == 0 {
			v.stopReading()
			// A shell layout change can rebuild the same visible pane in
			// this frame. Preserve the draft and any pending user action.
			c.Post(func() {
				if v.mounted == 0 && s.peerViewer == v {
					v.cancel()
					s.peerViewer = nil
				}
			})
		}
	})
	v.view()
	v.refresh()
}

func (v *peerBrowser) stopReading() {
	if v.stopTimer != nil {
		v.stopTimer()
		v.stopTimer = nil
	}
	if v.cancelRead != nil {
		v.cancelRead()
		v.cancelRead = nil
	}
}

type peerPage struct {
	tabs  []web.Tab
	tab   web.Tab
	image *ui.Bitmap
	tag   string
}

func currentPeerTab(tabs []web.Tab, id string) web.Tab {
	var active web.Tab
	for _, tab := range tabs {
		if tab.ID == id {
			return tab
		}
		if tab.Active || active.ID == "" {
			active = tab
		}
	}
	return active
}

func readyPeerPage(t web.Tab) bool {
	return t.ID != "" && t.Revision != 0 && !t.Loading && t.Error == ""
}

func samePeerPage(a, b web.Tab) bool {
	return readyPeerPage(a) && readyPeerPage(b) && a.ID == b.ID && a.Revision == b.Revision && a.URL == b.URL
}

func (v *peerBrowser) read(ctx context.Context, previous peerPage) (peerPage, error) {
	tab := previous.tab
	if !readyPeerPage(tab) {
		tabs, err := v.peer.ListBrowserTabs(ctx, v.session)
		if err != nil {
			return peerPage{}, err
		}
		tab = currentPeerTab(tabs, tab.ID)
		if !readyPeerPage(tab) {
			return peerPage{tabs: tabs, tab: tab}, nil
		}
	}
	tag := ""
	if previous.image != nil && samePeerPage(previous.tab, tab) {
		tag = previous.tag
	}
	frame, frameErr := v.peer.BrowserFrame(ctx, v.session, tab.ID, tag)
	// A navigation, tab closure or change of permissions during capture
	// invalidates even an unchanged picture.
	tabs, err := v.peer.ListBrowserTabs(ctx, v.session)
	if err != nil {
		return peerPage{}, err
	}
	page := peerPage{tabs: tabs, tab: currentPeerTab(tabs, tab.ID)}
	if samePeerPage(tab, page.tab) {
		if frameErr != nil {
			return peerPage{}, frameErr
		}
		page.tag = frame.Tag
		if tag != "" && frame.Tag == tag {
			page.image = previous.image
		} else {
			page.image, err = ui.DecodeBitmap(frame.Data)
		}
	}
	return page, err
}

func (v *peerBrowser) refresh() {
	if v.ctx.Err() != nil || v.mounted == 0 || v.busy.Peek() {
		return
	}
	v.stopReading()
	ctx, stop := context.WithCancel(v.ctx)
	v.cancelRead = stop
	previous := peerPage{tab: v.current.Peek(), tag: v.frameTag, image: v.image.Peek()}
	go func() {
		page, err := v.read(ctx, previous)
		if ctx.Err() != nil {
			return
		}
		v.owner.win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			stop()
			v.cancelRead = nil
			if err != nil {
				v.failed(err)
				return
			}
			v.problem.Set("")
			v.tabs.Set(page.tabs)
			v.selectPage(page.tab)
			v.frameTag = page.tag
			v.image.Set(page.image)
			v.fresh.Set(page.image != nil)
			delay := 350 * time.Millisecond
			if page.tab.ID == "" || page.tab.Error != "" {
				delay = 2 * time.Second
			}
			v.stopTimer = ui.Current().After(delay, v.refresh)
		})
	}()
}

func (v *peerBrowser) selectPage(tab web.Tab) {
	old := v.current.Peek()
	if old.ID != tab.ID || v.address.Peek() == old.URL {
		v.address.Set(tab.URL)
	}
	if !samePeerPage(old, tab) {
		v.frameTag = ""
		v.image.Set(nil)
		v.fresh.Set(false)
		v.text.Set("")
		v.scroll = web.Input{}
	}
	v.current.Set(tab)
}

func (v *peerBrowser) failed(err error) {
	v.stopReading()
	v.tabs.Set(nil)
	// A failed request does not establish that we navigated away. Drop
	// the frame and pending input gestures, but keep the draft until
	// a successful refresh can establish the page identity.
	v.frameTag = ""
	v.image.Set(nil)
	v.fresh.Set(false)
	v.scroll = web.Input{}
	v.problem.Set(err.Error())
}

// Only reads may be superseded. The next write requires a fresh user
// gesture, including after a disconnect with an unknown submission result.
func (v *peerBrowser) write(submitted string, run func(context.Context) (web.Tab, error)) {
	if v.ctx.Err() != nil || v.busy.Peek() {
		return
	}
	v.stopReading()
	v.busy.Set(true)
	v.fresh.Set(false)
	v.problem.Set("")
	go func() {
		tab, err := run(v.ctx)
		if v.ctx.Err() != nil {
			return
		}
		v.owner.win.Update(func() {
			if v.ctx.Err() != nil {
				return
			}
			v.busy.Set(false)
			if err != nil {
				v.failed(err)
				return
			}
			v.selectPage(tab)
			if submitted != "" && v.text.Peek() == submitted {
				v.text.Set("")
			}
			if pending := v.scroll; pending.DX != 0 || pending.DY != 0 {
				v.scroll = web.Input{}
				v.input(pending)
				return
			}
			v.refresh()
		})
	}()
}

func (v *peerBrowser) open(id, address string) {
	if v.busy.Peek() {
		v.owner.reportLinkError(errors.New(tr("Wait for the browser action to finish")))
		return
	}
	url, err := NormalizeURL(address)
	if err != nil {
		v.owner.reportLinkError(err)
		return
	}
	v.write("", func(ctx context.Context) (web.Tab, error) {
		return v.peer.OpenBrowserTab(ctx, v.session, id, url)
	})
}

func (v *peerBrowser) control(id string, action web.Navigation) {
	if id == "" {
		return
	}
	v.write("", func(ctx context.Context) (web.Tab, error) {
		return v.peer.ControlBrowserTab(ctx, v.session, id, action)
	})
}

func (v *peerBrowser) input(in web.Input) {
	tab := v.current.Peek()
	if v.image.Peek() == nil || tab.ID == "" || tab.Revision == 0 || !v.fresh.Peek() && in.Kind != "scroll" {
		return
	}
	in.Revision = tab.Revision
	if in.Kind == "scroll" && v.busy.Peek() {
		in.DX = min(8, max(-8, in.DX+v.scroll.DX))
		in.DY = min(8, max(-8, in.DY+v.scroll.DY))
		v.scroll = in
		return
	}
	if in.Kind == "scroll" && in.DX == 0 && in.DY == 0 {
		return
	}
	v.write(in.Text, func(ctx context.Context) (web.Tab, error) {
		return v.peer.SendBrowserInput(ctx, v.session, tab.ID, in)
	})
}
