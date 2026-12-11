package workbench

import (
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"path/filepath"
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

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type browser struct {
	data contracts.BrowserTab
	// file is the absolute path of a host file this surface renders itself
	// instead of loading a web address.
	file string
	// pageTitle is the document's own title. A preview keeps the file name as
	// its tab title but shows the document title beside the path.
	pageTitle    string
	address      string
	addressError string
	pageURL      string
	nextURLCheck time.Time
	device       int
	viewport     ui.Handle
	view         *mygo.WebView
	off          []func()
	zoom         float64
	annotation   *annotationSession
	scripts      *scriptQueue
	body         ui.Handle
	focusBody    bool
	addressInput ui.Handle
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
	if !strings.Contains(raw, "://") {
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

func (s *State) OpenBrowser(address string) { s.openBrowser(address) }

// OpenFilePreview renders a host file with the embedded browser. HTML keeps the
// document's own relative resources; PDF uses the platform webview's viewer.
func (s *State) OpenFilePreview(absolute, name string) error {
	if s.closed.Load() {
		return nil
	}
	if absolute == "" || !filepath.IsAbs(absolute) {
		return fmt.Errorf("file preview needs an absolute path")
	}
	if name == "" {
		name = filepath.Base(absolute)
	}
	for id, b := range s.browsers {
		if b.file != "" && sameHostPath(b.file, absolute) {
			s.choose("browser", id, b.data.Title)
			return nil
		}
	}
	s.nextBrowser++
	id := fmt.Sprintf("browser-%d", s.nextBrowser)
	b := &browser{
		data:      contracts.BrowserTab{ID: id, URL: absolute, Title: name},
		file:      absolute,
		address:   absolute,
		zoom:      1,
		focusBody: true,
	}
	s.browsers[id] = b
	s.choose("browser", id, name)
	s.createBrowserView(b)
	return nil
}

func (s *State) openBrowser(address string) {
	if s.closed.Load() {
		return
	}
	normalized := ""
	if strings.TrimSpace(address) != "" {
		var err error
		normalized, err = NormalizeURL(address)
		if err != nil {
			s.Error = err.Error()
			return
		}
	}
	s.nextBrowser++
	id := fmt.Sprintf("browser-%d", s.nextBrowser)
	b := &browser{data: contracts.BrowserTab{ID: id, URL: normalized, Title: "Browser"}, address: normalized, zoom: 1, focusBody: normalized != "", focusAddress: normalized == ""}
	s.browsers[id] = b
	s.choose("browser", id, "Browser")
	s.createBrowserView(b)
}

func (s *State) createBrowserView(b *browser) {
	if s.win == nil || b.data.URL == "" && b.file == "" {
		return
	}
	b.data.Loading = true
	// Subscribe before loading so even an immediate cached load is observed.
	view, err := s.win.NewWebView(mygo.WebViewOptions{})
	if err != nil {
		b.data.Loading = false
		b.data.Error = err.Error()
		return
	}
	b.view = view
	page := view.Page()
	b.scripts = newScriptQueue(s.ctx, page)
	update := func(fn func()) {
		s.win.Update(func() {
			if !s.closed.Load() && s.browsers[b.data.ID] == b && b.view == view {
				fn()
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
				for i := range s.tabs {
					if s.tabs[i].id == b.data.ID {
						s.tabs[i].title = title
					}
				}
			})
		}),
		page.OnDidNavigate(func(address string) {
			update(func() {
				b.stopAnnotation()
				b.syncPageURL(address)
				b.data.Loading = page.IsLoading()
				b.data.CanGoBack = page.CanGoBack()
				b.data.CanGoForward = page.CanGoForward()
			})
		}),
		page.OnDidFinishLoad(func() {
			update(func() {
				b.syncPageURL(page.URL())
				b.data.Loading = false
				b.data.Error = ""
				b.data.CanGoBack = page.CanGoBack()
				b.data.CanGoForward = page.CanGoForward()
			})
		}),
		page.OnDidFailLoad(func(err *mygo.LoadError) {
			description := err.Description
			update(func() { b.stopAnnotation(); b.data.Loading = false; b.data.Error = description })
		}),
		page.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if !b.allowsNavigation(e.URL) {
				e.PreventDefault()
				return
			}
			update(b.stopAnnotation)
		}),
	)
	if b.file != "" {
		if err := page.LoadFile(b.file); err != nil {
			b.data.Loading = false
			b.data.Error = err.Error()
		}
		return
	}
	if err := page.LoadURL(b.data.URL); err != nil {
		b.data.Loading = false
		b.data.Error = err.Error()
	}
}

func (b *browser) syncPageURL(address string) {
	if b.file != "" || address == "" || address == b.pageURL {
		return
	}
	if _, err := NormalizeURL(address); err != nil {
		return
	}
	b.pageURL = address
	if b.address == b.data.URL {
		b.address = address
	}
	b.data.URL = address
}

// Native document-commit events don't cover every SPA history change.
// Check the native URL only while this tab is visible.
func (b *browser) refreshPageURL() {
	c := ui.Current()
	if b.view == nil || b.file != "" || b.data.Error != "" {
		return
	}
	now := c.Now()
	if !now.Before(b.nextURLCheck) {
		b.nextURLCheck = now.Add(250 * time.Millisecond)
		page := b.view.Page()
		if !page.IsLoading() {
			previousURL := b.pageURL
			b.syncPageURL(page.URL())
			if b.pageURL != previousURL {
				b.stopAnnotation()
				b.data.Loading = false
				b.data.CanGoBack = page.CanGoBack()
				b.data.CanGoForward = page.CanGoForward()
			}
		}
	}
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(b.nextURLCheck.Sub(now))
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

func (b *browser) close() {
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
	c := ui.Current()
	b := s.browsers[id]
	if b == nil {
		return
	}
	b.refreshPageURL()
	p := s.palette()
	addressError := tr(b.addressError)
	if b.annotation != nil {
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(0, ui.KeyEscape, b.stopAnnotation)
	}
	// TODO(mygo 1.0): .BorderColor(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(p.Shell) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(38), style.Padding(0, 8), style.Gap(4), style.Align(style.Center), style.BorderColor(p.Border), style.Background(p.Shell), style.BorderWidth(1, 0, 1, 0)).Children(func() {
		ui.ButtonBase().Key("browser-back:"+id).Label(tr("Back")).Disabled(!b.data.CanGoBack).Style(style.Width(24), style.Height(24)).Tooltip(tr("Back")).OnClick(func() {
			if b.view != nil {
				b.stopAnnotation()
				b.focusBody = true
				b.view.Page().GoBack()
			}
		}).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(assets.Icon("arrow-left")).Style(style.Width(14), style.Height(14), style.TextColor(p.Muted))
		})
		ui.ButtonBase().Key("browser-forward:"+id).Label(tr("Forward")).Disabled(!b.data.CanGoForward).Style(style.Width(24), style.Height(24)).Tooltip(tr("Forward")).OnClick(func() {
			if b.view != nil {
				b.stopAnnotation()
				b.focusBody = true
				b.view.Page().GoForward()
			}
		}).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(assets.Icon("arrow-right")).Style(style.Width(14), style.Height(14), style.TextColor(p.Muted))
		})
		ui.ButtonBase().Key("browser-reload:"+id).Label(tr("Reload page")).Disabled(b.data.URL == "" && b.file == "").Style(style.Width(24), style.Height(24), style.Radius(6)).Tooltip(tr("Reload page")).OnClick(func() {
			if b.view != nil {
				b.stopAnnotation()
				b.data.Loading = true
				if b.file != "" {
					b.data.Error = ""
					if err := b.view.Page().LoadFile(b.file); err != nil {
						b.data.Loading = false
						b.data.Error = err.Error()
					}
					return
				}
				b.view.Page().Reload()
			} else {
				s.navigateBrowser(b)
			}
		}).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(assets.Icon("refresh")).Style(style.Width(14), style.Height(14), style.TextColor(p.Muted))
		})
		// TODO(mygo 1.0): .Background(sourceInk(p.Dark, .035)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(24), style.Padding(0, 8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(sourceInk(p.Dark, .035))).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if b.file != "" {
				// A preview shows the host path the file was opened from; it is
				// not an editable address.
				// TODO(mygo 1.0): .TextColor(p.Faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(assets.Icon(previewIcon(b.file))).Style(style.Width(12), style.Height(12), style.TextColor(p.Faint))
				label := b.file
				if b.pageTitle != "" && b.pageTitle != filepath.Base(b.file) {
					label = b.file + " — " + b.pageTitle
				}
				// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				address := ui.Text(label).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(p.Muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).TruncateMiddle()
				// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
				ui.TooltipWhenTruncated(address, address, label)
				return
			}
			// TODO(mygo 1.0): .TextColor(p.Faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(assets.Icon("globe")).Style(style.Width(12), style.Height(12), style.TextColor(p.Faint))
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep b.address in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			in := ui.TextInputBase(&b.address).
				Placeholder(tr("Enter URL")).
				OnSubmit(func() { s.navigateBrowser(b) }).Key("browser-address:"+id).Bind(&b.addressInput).
				Label(tr("Website address")).Style(style.Grow(1), style.MinWidth(0), style.FontSize(design.TextSize(design.TextBase))).Invalid(addressError != "").Description(addressError).
				OnChange(func() { b.addressError = "" })
			if b.focusAddress {
				// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
				in.Focus()
				b.focusAddress = false
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if in.Focused() || b.address != b.data.URL {
				ui.ButtonBase().Key("browser-go:"+id).Label(tr("Go to address")).Style(style.Width(18), style.Height(18), style.Radius(4)).OnClick(func() { s.navigateBrowser(b) }).Children(func() {
					// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(assets.Icon("return")).Style(style.Width(12), style.Height(12), style.TextColor(p.Muted))
				})
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if b.file == "" {
			deviceColor := p.Muted
			if b.device != 0 {
				deviceColor = p.Accent
			}
			ui.ButtonBase().Key("browser-mobile:"+id).Label(tr("Device viewport")).Tooltip(tr("Device viewport")).
				Style(style.Width(24), style.Height(24), style.Radius(6)).PopoverMenuButton(func(menu *ui.Menu) {
				for index, device := range browserDevices {
					label := tr(device.name)
					if index != 0 {
						label = fmt.Sprintf("%s (%d × %d)", label, device.width, device.height)
					}
					// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
					if menu.Item(label).Radio(index == b.device).Chosen() && index != b.device {
						b.stopAnnotation()
						b.device = index
					}
				}
			}).Children(func() {
				// TODO(mygo 1.0): .TextColor(deviceColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(assets.Icon("smartphone")).Style(style.Width(14), style.Height(14), style.TextColor(deviceColor))
			})

			// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			services := c.Services()
			label := "Annotate an element"
			if b.annotation != nil {
				label = "Stop annotating"
			}
			button := ui.ButtonBase().Key("browser-annotate:"+id).Label(tr(label)).Tooltip(tr(label)).Style(style.Width(24), style.Height(24), style.Radius(6)).Disabled(b.view == nil || b.data.Loading || b.data.Error != "" || s.OnAnnotation == nil).OnClick(func() { s.toggleAnnotation(b) })
			color := p.Muted
			if b.annotation != nil {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				button.Background(sourceInk(p.Dark, .1))
				color = p.Accent
			}
			button.Children(func() {
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(assets.Icon("cursor-square")).Style(style.Width(14), style.Height(14), style.TextColor(color))
			})
			ui.ButtonBase().Key("browser-external:"+id).Label(tr("Open in default browser")).Tooltip(tr("Open in default browser")).Disabled(b.data.URL == "").Style(style.Width(24), style.Height(24), style.Radius(6)).OnClick(func() { services.OpenURL(b.data.URL) }).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(assets.Icon("arrow-up-right")).Style(style.Width(14), style.Height(14), style.TextColor(p.Muted))
			})
		}
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if addressError != "" {
		// TODO(mygo 1.0): .Background(p.Shell) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key("browser-address-error:"+id).Role(ui.RoleAlert).Label(addressError).
			Style(style.Width(style.Fill), style.Padding(5, 8), style.Background(p.Shell)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.Readable(p.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(addressError).Style(style.Width(style.Fill), style.TextColor(p.Readable(p.Danger)))
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if b.data.Error != "" {
		ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
			ui.Text(tr("This page could not be loaded.")).Style(style.FontSize(design.TextSize(design.TextLarge)))
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(b.data.Error).Style(style.TextColor(p.Muted), style.MaxWidth(400))
			designsystem.TextButton(tr("Try again"), designsystem.ButtonPlain).OnClick(func() { s.navigateBrowser(b) })
		})
		return
	}
	if b.view != nil {
		b.renderPage()
		return
	}
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
		ui.Text(tr("Open a website")).Style(style.FontSize(design.TextSize(design.TextLarge)))
		// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(b.data.URL).Style(style.TextColor(p.Muted))
	})
}

func (b *browser) renderPage() {
	const (
		gutter = 12
		bezel  = 9
		rim    = 1
	)
	bounds := b.viewport.Bounds()
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	viewport := ui.Column().Bind(&b.viewport).Style(style.Grow(1), style.Width(style.Fill), style.Overflow(style.Clip))
	viewport.Children(func() {
		frame := ui.Column().Style(style.Grow(1), style.Width(style.Fill))
		if b.device != 0 {
			device := browserDevices[b.device]
			w := float32(device.width + 2*(bezel+rim))
			h := float32(device.height + 2*(bezel+rim))
			scale := float32(1)
			if bounds.W > 2*gutter && bounds.H > 2*gutter {
				scale = min(1, (bounds.W-2*gutter)/w, (bounds.H-2*gutter)/h)
			}
			// The native WebView keeps its layout size under a UI transform.
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
			// TODO(mygo 1.0): a transform's origin is an attribute in 1.0 (s.Origin(x, y), fractions of the box, its center when not set)
			// TODO(mygo 1.0): .Size is an attribute now: put s.Width(…), s.Height(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Top is an attribute now: put s.Top(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Absolute is an attribute now: put s.Position(s.Absolute) in the element's Style, given a signal or a function of the state
			frame.Absolute().Top(gutter).Left(max(0, (bounds.W-w*scale)/2)).Size(w, h).
				TransformOrigin(0, 0).Scale(scale, scale).
				Padding(bezel).Radius(30).
				Background(style.RGB(25, 26, 29)).Border(rim, style.RGB(83, 85, 92))
		}
		page := b.view.Page()
		frame.Children(func() {
			body := ui.WebView(b.view).Key("browser-page:"+b.data.ID).Bind(&b.body).Style(style.Grow(1), style.Width(style.Fill)).
				OnShortcut(ui.Cmd, ui.KeyEqual, func() { b.zoom = min(b.zoom+.1, 3); page.SetZoomFactor(b.zoom) }).
				OnShortcut(ui.Cmd, ui.KeyMinus, func() { b.zoom = max(b.zoom-.1, .25); page.SetZoomFactor(b.zoom) })
			if b.device != 0 {
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				body.Radius(20)
			}
			if b.focusBody {
				// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
				body.Focus()
				b.focusBody = false
			}
		})
	})
}

func (s *State) navigateBrowser(b *browser) {
	if s.closed.Load() || s.browsers[b.data.ID] != b {
		return
	}
	if b.file != "" {
		b.stopAnnotation()
		b.focusBody = true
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
	address, err := NormalizeURL(b.address)
	if err != nil {
		b.addressError = err.Error()
		return
	}
	b.stopAnnotation()
	b.address = address
	b.addressError = ""
	b.data.URL = address
	b.data.Error = ""
	b.focusBody = true
	if b.view == nil {
		s.createBrowserView(b)
		return
	}
	page := b.view.Page()
	b.pageURL = page.URL()
	b.data.Loading = true
	if err := page.LoadURL(address); err != nil {
		b.data.Error = err.Error()
		b.data.Loading = false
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
