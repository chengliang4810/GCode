package workbench

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/linktarget"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type browserTab struct {
	ID           string
	URL          string
	Title        string
	Loading      bool
	CanGoBack    bool
	CanGoForward bool
	Error        string
}

type browser struct {
	mounted       int
	picked        ui.Signal[*contracts.Annotation]
	parked        int
	hidePIPUntil  time.Time
	previewAnchor *ui.Signal[ui.Point]
	data          browserTab
	pinned        bool
	automated     bool
	remote        bool
	shared        bool
	shareCtx      context.Context
	cancelShare   context.CancelFunc
	paused        bool
	agentCtx      context.Context
	cancelAgent   context.CancelFunc
	owner         string
	actions       *browserActions
	loaded        chan struct{}
	document      uint64
	lastUse       time.Time
	crashed       bool
	frame         *browserFrame
	environment   string
	session       *mygo.Session
	console       []string
	// file is the absolute path of a host file this surface renders itself
	// instead of loading a web address.
	file string
	// pageTitle is the document's own title. A preview keeps the file name as
	// its tab title but shows the document title beside the path.
	pageTitle    string
	address      *ui.Signal[string]
	addressError *ui.Signal[string]
	pageURL      string
	revision     *ui.Signal[uint64]
	focusRequest *ui.Signal[uint64]
	device       *ui.Signal[int]
	deviceMenu   *ui.Signal[bool]
	view         *mygo.WebView
	off          []func()
	zoom         float64
	annotation   *annotationSession
	translation  *browserTranslation
	scripts      *scriptQueue
	focusBody    bool
	focusAddress bool
}

var browserDevices = [...]struct {
	name          string
	width, height int
}{
	{name: "Desktop viewport"},
	{name: "iPhone SE", width: 375, height: 667},
	{name: "iPhone 13 / 14", width: 390, height: 844},
	{name: "iPhone 15 Pro Max", width: 430, height: 932},
	{name: "Pixel 7", width: 412, height: 915},
	{name: "iPad mini", width: 744, height: 1133},
	{name: "iPad Air 11″", width: 820, height: 1180},
}

// NormalizeURL accepts HTTP(S) navigation only. App pages and local files
// are deliberately not reachable from the address bar of the external browser.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("enter a website address")
	}
	if !linktarget.HasURLScheme(raw) {
		scheme := "https://"
		if candidate, err := url.Parse("http://" + raw); err == nil {
			host := candidate.Hostname()
			ip, _ := netip.ParseAddr(host)
			if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") || ip.Unmap().IsLoopback() {
				scheme = "http://"
			}
		}
		raw = scheme + raw
	}
	target, err := linktarget.Parse(raw)
	if err != nil || target.Kind != linktarget.Web {
		return "", fmt.Errorf("enter an HTTP or HTTPS website address")
	}
	return target.URL, nil
}

func (s *State) OpenBrowser(address string) { s.openBrowser("", address) }

// OpenFilePreview renders a host file with the embedded browser. HTML keeps the
// document's own relative resources; PDF uses the platform webview's viewer.
func (s *State) OpenFilePreview(absolute, name string) error {
	_, err := s.openFilePreview("", absolute, name)
	return err
}

// browserTabID picks the ID a browser surface opened in this workspace takes: a
// tab handed over from another workspace keeps its own ID (wanted), so a moved
// tab still names the same surface and undo puts it back in its recorded order;
// a fresh browser takes the next browser-N. The empty string reports that
// wanted is already taken here.
func (s *State) browserTabID(wanted string) string {
	if wanted == "" {
		s.nextBrowser++
		return fmt.Sprintf("browser-%d", s.nextBrowser)
	}
	// The live registry includes background conversations. A saved tab list
	// can still name a browser that has since moved to another workbench.
	if s.browsers[wanted] != nil || s.tabIndex("browser", wanted) >= 0 {
		return ""
	}
	// Fresh browsers continue after the handed-over number, so a new tab never
	// collides with the one that kept its old ID.
	if number, ok := strings.CutPrefix(wanted, "browser-"); ok {
		if n, err := strconv.Atoi(number); err == nil && n > s.nextBrowser {
			s.nextBrowser = n
		}
	}
	return wanted
}

// openFilePreview opens a host file preview, taking wanted as its tab ID when
// it is non-empty and the next browser-N otherwise. A workspace that already
// previews the same file selects that tab and reports its ID instead of making
// a second preview. It reports the preview tab's ID.
func (s *State) openFilePreview(wanted, absolute, name string) (string, error) {
	if s.closed.Load() {
		return "", nil
	}
	if absolute == "" || !filepath.IsAbs(absolute) {
		return "", fmt.Errorf("file preview needs an absolute path")
	}
	if name == "" {
		name = filepath.Base(absolute)
	}
	for id, b := range s.browsers {
		if b.file != "" && s.tabIndex("browser", id) >= 0 && sameHostPath(b.file, absolute) {
			s.choose("browser", id, b.data.Title)
			return id, nil
		}
	}
	id := s.browserTabID(wanted)
	if id == "" {
		return "", fmt.Errorf("browser tab %s is already open", wanted)
	}
	b := &browser{
		data:    browserTab{ID: id, URL: absolute, Title: name},
		owner:   s.scopeID,
		file:    absolute,
		address: ui.NewSignal(absolute), addressError: ui.NewSignal(""), device: ui.NewSignal(0), revision: ui.NewSignal(uint64(0)), focusRequest: ui.NewSignal(uint64(0)),
		zoom:      1,
		focusBody: true,
	}
	s.browsers[id] = b
	s.choose("browser", id, name)
	s.createBrowserView(b)
	return id, nil
}

// openBrowser opens a browser tab, taking wanted as its ID when it is non-empty
// and the next browser-N otherwise. It reports the opened tab's ID, empty when
// the address was refused or wanted is already taken here.
func (s *State) openBrowser(wanted, address string) string {
	return s.openBrowserWithEnvironment(wanted, address, "")
}

func (s *State) openBrowserIn(address, environment string) string {
	return s.openBrowserWithEnvironment("", address, environment)
}

func (s *State) openBrowserWithEnvironment(wanted, address, environment string) string {
	if s.closed.Load() {
		return ""
	}
	normalized := ""
	if strings.TrimSpace(address) != "" {
		var err error
		normalized, err = NormalizeURL(address)
		if err != nil {
			s.Error = err.Error()
			return ""
		}
	}
	id := s.browserTabID(wanted)
	if id == "" {
		return ""
	}
	b := newBrowser(id, normalized)
	b.environment = environment
	b.owner = s.scopeID
	s.browsers[id] = b
	s.choose("browser", id, "Browser")
	s.createBrowserView(b)
	return id
}

func newBrowser(id, address string) *browser {
	return &browser{
		data:    browserTab{ID: id, URL: address, Title: "Browser"},
		address: ui.NewSignal(address), addressError: ui.NewSignal(""),
		device: ui.NewSignal(0), revision: ui.NewSignal(uint64(0)), focusRequest: ui.NewSignal(uint64(0)),
		zoom: 1, focusBody: address != "", focusAddress: address == "", lastUse: time.Now(),
	}
}

func (s *State) createBrowserView(b *browser) {
	if s.win == nil || b.data.URL == "" && b.file == "" {
		return
	}
	options, err := s.browserPageOptions(b)
	if err != nil {
		b.data.Error = err.Error()
		return
	}
	b.startLoad()
	view, err := s.win.NewWebView(mygo.WebViewOptions{Page: options})
	if err != nil {
		b.finishLoad()
		b.data.Error = err.Error()
		return
	}
	b.view = view
	s.browserViewsChanged()
	b.off = append(b.off, s.browserViewsChanged)
	b.data.Error = ""
	page := view.Page()
	if b.zoom != 1 {
		page.SetZoomFactor(b.zoom)
	}
	s.bindBrowserPage(b)
	b.scripts = newScriptQueue(s.ctx, page)
	update := func(fn func()) {
		s.win.Update(func() {
			if !s.closed.Load() && s.browsers[b.data.ID] == b && b.view == view {
				fn()
				b.changed()
			}
		})
	}
	b.off = append(b.off,
		page.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
			e.PreventDefault()
			title := e.Title
			update(func() {
				if b.file != "" {
					// A preview keeps the file name so the tab stays findable,
					// but the document's own title still describes the page.
					b.pageTitle = title
					return
				}
				b.data.Title = title
				s.historyFor(b).title(b.pageURL, title)
				for i := range s.tabs {
					if s.tabs[i].kind == "browser" && s.tabs[i].id == b.data.ID {
						s.renameTab(i, title)
					}
				}
				s.saveBrowserOwner(b)
			})
		}),
		page.OnDidNavigate(func(address string) {
			update(func() {
				b.stopAnnotation()
				b.syncPageURL(address)
				s.saveBrowserOwner(b)
				s.historyFor(b).visit(address)
				if !page.IsLoading() {
					b.finishLoad()
				}
				b.data.CanGoBack = page.CanGoBack()
				b.data.CanGoForward = page.CanGoForward()
			})
		}),
		page.OnDidFinishLoad(func() {
			update(func() { s.browserLoaded(b) })
		}),
		page.OnDidFailLoad(func(err *mygo.LoadError) {
			description := err.Description
			update(func() { b.stopAnnotation(); b.finishLoad(); b.data.Error = description })
		}),
		page.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if !b.allowsNavigation(e.URL) {
				e.PreventDefault()
				return
			}
			update(func() { b.stopAnnotation(); b.startLoad() })
		}),
	)
	if b.file != "" {
		if err := page.LoadFile(b.file); err != nil {
			b.finishLoad()
			b.data.Error = err.Error()
		}
		return
	}
	if err := page.LoadURL(b.data.URL); err != nil {
		b.finishLoad()
		b.data.Error = err.Error()
	}
}

func (s *State) browserLoaded(b *browser) {
	b.picked.Set(nil)
	page, previous := b.view.Page(), b.pageURL
	b.syncPageURL(page.URL())
	s.saveBrowserOwner(b)
	if b.pageURL != previous {
		s.historyFor(b).visit(b.pageURL)
	}
	b.finishLoad()
	b.data.Error = ""
	b.crashed = false
	b.data.CanGoBack = page.CanGoBack()
	b.data.CanGoForward = page.CanGoForward()
}

func (b *browser) syncPageURL(address string) {
	if b.file != "" || address == "" || address == b.pageURL {
		return
	}
	if _, err := NormalizeURL(address); err != nil {
		return
	}
	if b.pageURL != "" && b.loaded == nil {
		b.stopTranslation()
		b.document++
	}
	b.picked.Set(nil)
	b.pageURL = address
	if b.address.Peek() == b.data.URL {
		b.address.Set(address)
	}
	b.data.URL = address
}

// A single-page app can change the URL without a native document commit.
// The first observer of the new address also updates the owning tab list.
func (s *State) refreshPageURL(b *browser) {
	if b.view == nil || b.file != "" || b.data.Error != "" || b.loaded != nil {
		return
	}
	page := b.view.Page()
	if page.IsLoading() {
		return
	}
	previousURL := b.pageURL
	b.syncPageURL(page.URL())
	if b.pageURL != previousURL {
		b.stopAnnotation()
		b.data.CanGoBack = page.CanGoBack()
		b.data.CanGoForward = page.CanGoForward()
		s.saveBrowserOwner(b)
		s.historyFor(b).visit(b.pageURL)
		b.changed()
	}
}

func (b *browser) changed() {
	b.revision.Update(func(revision uint64) uint64 { return revision + 1 })
}

func (b *browser) bodyFocusRequests() *ui.Signal[uint64] {
	if b.focusRequest == nil {
		b.focusRequest = ui.NewSignal(uint64(0))
	}
	return b.focusRequest
}

func (b *browser) requestBodyFocus() {
	b.focusBody = true
	b.bodyFocusRequests().Update(func(revision uint64) uint64 { return revision + 1 })
}

// allowsNavigation accepts HTTP(S) addresses. A file preview also follows
// the file URLs its own document loads, but the address bar stays HTTP-only.
func (b *browser) allowsNavigation(address string) bool {
	if _, err := NormalizeURL(address); err == nil {
		return true
	}
	if b.file == "" {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(address))
	return strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, "about:")
}

func (s *State) releaseBrowser(b *browser) {
	if s.browserPreviewID == b.data.ID {
		s.browserPreviewID = ""
	}
	delete(s.browsers, b.data.ID)
	b.close()
	s.browserViewsChanged()
}

func (b *browser) close() {
	if b.cancelShare != nil {
		b.cancelShare()
	}
	if b.cancelAgent != nil {
		b.cancelAgent()
	}
	b.dropView()
}

func (b *browser) dropView() {
	b.stopTranslation()
	b.finishLoad()
	b.frame = nil
	b.stopAnnotation()
	for _, off := range b.off {
		off()
	}
	b.off = nil
	if b.scripts != nil {
		b.scripts.close()
		b.scripts = nil
	}
	if b.view != nil {
		b.view.Destroy()
		b.view = nil
	}
}

func (s *State) browserView(id string) {
	b := s.browsers[id]
	if b == nil {
		return
	}
	pane := ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
	s.browserShortcuts(pane, b)
	pane.Children(func() { s.browserContent(pane, b) })
}

func (s *State) browserContent(pane ui.Element, b *browser) {
	c, id := ui.Current(), b.data.ID
	if b.file == "" && s.win != nil {
		var poll func()
		var cancel func()
		poll = func() {
			s.refreshPageURL(b)
			cancel = c.After(250*time.Millisecond, poll)
		}
		cancel = c.After(0, poll)
		ui.OnCleanup(func() { cancel() })
	}
	p := s.palette()
	addressError := func() string { return tr(b.addressError.Get()) }
	ui.Row().Style(style.Height(38), style.Padding(0, 4), style.Gap(1), style.Align(style.Center), style.BorderColor(p.Border), style.Background(p.Shell), style.BorderWidth(1, 0, 1, 0)).Children(func() {
		s.browserNavigation(b)
		s.browserEnvironmentButton(b)
		s.browserControlButton(b)
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(24), style.Padding(0, 8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(sourceInk(p.Dark, .035))).Children(func() {
			if b.file != "" {
				// A preview shows the host path the file was opened from; it is
				// not an editable address.
				ui.Icon(assets.Icon(previewIcon(b.file))).Style(style.Width(12), style.Height(12), style.TextColor(p.Faint))
				label := func() string {
					b.revision.Get()
					if b.pageTitle != "" && b.pageTitle != filepath.Base(b.file) {
						return b.file + " — " + b.pageTitle
					}
					return b.file
				}
				address := ui.Text(label).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(p.Muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).TruncateMiddle()
				address.TooltipTruncated()
				return
			}
			in := ui.TextInputBase(b.address).Placeholder(tr("Enter URL"))
			pane.OnShortcut(ui.Cmd, ui.KeyL, func() { in.Focus() })
			in.Key("browser-address:"+id).
				Label(tr("Website address")).Style(style.Grow(1), style.MinWidth(0), style.AlignSelf(style.Stretch), style.FontSize(design.TextSize(design.TextBase))).Invalid(func() bool { return addressError() != "" }).Description(addressError)
			if b.focusAddress {
				in.AutoFocus()
				b.focusAddress = false
			}
			focused := ui.NewSignal(false)
			submit := s.browserAddressHistory(b, in, focused)
			ui.Show(func() bool { b.revision.Get(); return focused.Get() || b.address.Get() != b.data.URL }, func() {
				ui.ButtonBase().Key("browser-go:"+id).Label(tr("Go to address")).Style(style.Width(18), style.Height(18), style.Radius(4)).OnClick(submit).Children(func() {
					ui.Icon(assets.Icon("return")).Style(style.Width(12), style.Height(12), style.TextColor(p.Muted))
				})
			})
		})
		if b.file == "" {
			deviceColor := func() style.Color {
				if b.device.Get() != 0 {
					return p.Accent
				}
				return p.Muted
			}
			if b.deviceMenu == nil {
				b.deviceMenu = ui.NewSignal(false)
			}
			trigger := ui.ButtonBase().Key("browser-mobile:"+id).Label(tr("Device viewport")).Tooltip(tr("Device viewport")).
				Style(style.Width(24), style.Height(24), style.Radius(6)).Children(func() {
				ui.Icon(assets.Icon("smartphone")).Style(style.Width(14), style.Height(14), style.TextColor(deviceColor))
			})
			menu := trigger.MenuBase(b.deviceMenu)
			menu.Popup(func(panel ui.Element) {
				designsystem.SelectPopup(panel, menu.Trigger)
				for index, device := range browserDevices {
					label := tr(device.name)
					if index != 0 {
						label = fmt.Sprintf("%s (%d × %d)", label, device.width, device.height)
					}
					item := menu.Item().Role(ui.RoleMenuItemRadio).Label(label).
						Checked(func() bool { return index == b.device.Get() })
					designsystem.SelectItem(item).Style(style.Align(style.Center)).Children(func() {
						ui.Box().Style(style.Width(12), style.Height(12)).Children(func() {
							ui.Show(func() bool { return index == b.device.Get() }, func() {
								ui.Icon(assets.Icon("check")).Style(style.Width(12), style.Height(12))
							})
						})
						ui.Text(label)
					}).OnClick(func() {
						if index != b.device.Peek() {
							b.stopAnnotation()
							b.device.Set(index)
							b.changed()
						}
					})
				}
			})

			ui.Show(func() bool {
				b.revision.Get()
				pick := b.picked.Get()
				return pick != nil && pick.URL == b.data.URL && !b.data.Loading
			}, func() {
				s.quoteHandle("browser-quote:"+id, "Drag selected element to chat", func() any {
					if pick := b.picked.Peek(); pick != nil && pick.URL == b.data.URL {
						return ElementQuote(*pick)
					}
					return nil
				})
			})
			ui.DynamicOn(func() bool { b.revision.Get(); return b.annotation != nil }, func(active bool) {
				label := "Annotate an element"
				if active {
					label = "Stop annotating"
				}
				button := ui.ButtonBase().Key("browser-annotate:"+id).Label(tr(label)).Tooltip(tr(label)).Style(style.Width(24), style.Height(24), style.Radius(6)).Disabled(func() bool {
					b.revision.Get()
					return b.view == nil || b.data.Loading || b.data.Error != "" || s.OnAnnotation == nil
				}).OnClick(func() { b.setPaused(true); s.toggleAnnotation(b); b.changed() })
				color := p.Muted
				if active {
					button.Style(style.Background(sourceInk(p.Dark, .1)))
					color = p.Accent
				}
				button.Children(func() {
					ui.Icon(assets.Icon("cursor-square")).Style(style.Width(14), style.Height(14), style.TextColor(color))
				})
			})
			browserActionButton(b, "external", "arrow-up-right", "Open in default browser").
				Disabled(func() bool { b.revision.Get(); return b.data.URL == "" }).
				OnClick(func() { c.OpenURL(b.data.URL) })
			if b.personalEnvironment() {
				s.browserMoreButton(b)
			}
		}
	})
	s.browserActionRows(b)
	ui.Show(func() bool { return addressError() != "" }, func() {
		ui.Row().Key("browser-address-error:"+id).Role(ui.RoleAlert).Label(addressError).
			Style(style.Width(style.Fill), style.Padding(5, 8), style.Background(p.Shell)).Children(func() {
			ui.Text(addressError).Style(style.Width(style.Fill), style.TextColor(p.Readable(p.Danger)))
		})
	})
	type pageState struct {
		problem string
		view    *mygo.WebView
	}
	ui.DynamicOn(func() pageState {
		b.revision.Get()
		return pageState{b.data.Error, b.view}
	}, func(state pageState) {
		if state.problem != "" {
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
				ui.Text(tr("This page could not be loaded.")).Style(style.FontSize(design.TextSize(design.TextLarge)))
				ui.Text(state.problem).Style(style.TextColor(p.Muted), style.MaxWidth(400))
				designsystem.TextButton(tr("Try again"), designsystem.ButtonPlain).OnClick(func() { s.navigateBrowser(b) })
			})
			return
		}
		if state.view != nil {
			b.mounted++
			c.Post(func() {
				if s.browsers[id] == b && !s.closed.Load() {
					s.touchBrowser(b)
					s.browserViewsChanged()
				}
			})
			ui.OnCleanup(func() {
				b.mounted--
				c.Post(s.browserViewsChanged)
			})
			b.renderPage()
			return
		}
		ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
			ui.Text(tr("Open a website")).Style(style.FontSize(design.TextSize(design.TextLarge)))
			ui.Text(func() string { b.revision.Get(); return b.data.URL }).Style(style.TextColor(p.Muted))
		})
	})
}

func (b *browser) renderPage() {
	const (
		gutter = 12
		bezel  = 9
		rim    = 1
	)
	viewport := ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Overflow(style.Clip))
	size := viewport.Size()
	viewport.Children(func() {
		frame := ui.Column().Style(style.Dynamic(func() style.Attr {
			index := b.device.Get()
			if index == 0 {
				return style.Of(style.Position(style.Relative), style.Grow(1), style.Width(style.Fill))
			}
			device := browserDevices[index]
			w, h := float32(device.width+2*(bezel+rim)), float32(device.height+2*(bezel+rim))
			bounds := size.Get()
			scale := float32(1)
			if bounds.Width > 2*gutter && bounds.Height > 2*gutter {
				scale = min(1, (bounds.Width-2*gutter)/w, (bounds.Height-2*gutter)/h)
			}
			return style.Of(style.Position(style.Absolute), style.Top(gutter), style.Left(max(0, (bounds.Width-w*scale)/2)),
				style.Width(w), style.Height(h), style.Origin(0, 0), style.Scale(scale), style.Padding(bezel),
				style.Radius(30), style.Background(style.RGB(25, 26, 29)), style.BorderWidth(rim), style.BorderColor(style.RGB(83, 85, 92)))
		}))
		frame.Children(func() {
			body := ui.WebView(b.view).Key("browser-page:"+b.data.ID).Style(style.Grow(1), style.Width(style.Fill))
			body.Style(style.Radius(func() float32 {
				if b.device.Get() != 0 {
					return 20
				}
				return 0
			}))
			ui.Watch(b.bodyFocusRequests().Get, func(_, _ uint64) {
				if b.focusBody {
					body.Focus()
					b.focusBody = false
				}
			})
		})
	})
}

func (s *State) navigateBrowser(b *browser) {
	if s.closed.Load() || s.browsers[b.data.ID] != b {
		return
	}
	defer b.changed()
	if b.file != "" {
		b.stopAnnotation()
		b.requestBodyFocus()
		b.data.Error = ""
		if b.view == nil {
			s.createBrowserView(b)
			return
		}
		b.data.Loading = true
		if err := b.view.Page().LoadFile(b.file); err != nil {
			b.data.Loading = false
			b.data.Error = err.Error()
		}
		return
	}
	address, err := NormalizeURL(b.address.Peek())
	if err != nil {
		b.addressError.Set(err.Error())
		return
	}
	if s.openFromPinned(b, address) {
		return
	}
	b.setPaused(true)
	s.loadAddress(b, address, true)
}

func (s *State) loadAddress(b *browser, address string, focus bool) {
	s.touchBrowser(b)
	b.stopAnnotation()
	b.picked.Set(nil)
	b.address.Set(address)
	b.addressError.Set("")
	b.data.URL = address
	b.data.Error = ""
	if focus {
		b.requestBodyFocus()
	}
	if b.view == nil {
		s.createBrowserView(b)
		return
	}
	page := b.view.Page()
	b.pageURL = page.URL()
	b.startLoad()
	if err := page.LoadURL(address); err != nil {
		b.data.Error = err.Error()
		b.finishLoad()
	}
}

// previewIcon selects the tab's identity inside the preview header.
func previewIcon(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		return "document"
	case ".html", ".htm", ".xhtml":
		return "file-code"
	}
	return "document"
}
