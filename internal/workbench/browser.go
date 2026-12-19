package workbench

import (
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gcode/internal/assets"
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
	data browserTab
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
	if s.browsers[wanted] != nil || s.tabIndex("browser", wanted) >= 0 {
		return ""
	}
	for _, scope := range s.scopes {
		for _, tab := range scope.tabs {
			if tab.kind == "browser" && tab.id == wanted {
				return ""
			}
		}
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
		if b.file != "" && sameHostPath(b.file, absolute) {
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
	b := &browser{data: browserTab{ID: id, URL: normalized, Title: "Browser"}, address: ui.NewSignal(normalized), addressError: ui.NewSignal(""), device: ui.NewSignal(0), revision: ui.NewSignal(uint64(0)), focusRequest: ui.NewSignal(uint64(0)), zoom: 1, focusBody: normalized != "", focusAddress: normalized == ""}
	s.browsers[id] = b
	s.choose("browser", id, "Browser")
	s.createBrowserView(b)
	return id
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
				for i := range s.tabs {
					if s.tabs[i].id == b.data.ID {
						s.renameTab(i, title)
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
	if b.address.Peek() == b.data.URL {
		b.address.Set(address)
	}
	b.data.URL = address
}

// Native document-commit events don't cover every SPA history change.
// Check the native URL only while this tab is visible.
func (b *browser) refreshPageURL() {
	if b.view == nil || b.file != "" || b.data.Error != "" {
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
		b.data.Loading = false
		b.data.CanGoBack = page.CanGoBack()
		b.data.CanGoForward = page.CanGoForward()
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
	if b.file == "" && s.win != nil {
		var poll func()
		var cancel func()
		poll = func() {
			b.refreshPageURL()
			cancel = c.After(250*time.Millisecond, poll)
		}
		poll()
		ui.OnCleanup(func() { cancel() })
	}
	p := s.palette()
	addressError := func() string { return tr(b.addressError.Get()) }
	ui.Show(func() bool { b.revision.Get(); return b.annotation != nil }, func() { ui.Shortcut(0, ui.KeyEscape, func() { b.stopAnnotation(); b.changed() }) })
	// TODO(mygo 1.0): .BorderColor(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(p.Shell) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(38), style.Padding(0, 8), style.Gap(4), style.Align(style.Center), style.BorderColor(p.Border), style.Background(p.Shell), style.BorderWidth(1, 0, 1, 0)).Children(func() {
		ui.ButtonBase().Key("browser-back:"+id).Label(tr("Back")).Disabled(func() bool { b.revision.Get(); return !b.data.CanGoBack }).Style(style.Width(24), style.Height(24)).Tooltip(tr("Back")).OnClick(func() {
			if b.view != nil {
				b.stopAnnotation()
				b.requestBodyFocus()
				b.view.Page().GoBack()
			}
		}).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(assets.Icon("arrow-left")).Style(style.Width(14), style.Height(14), style.TextColor(p.Muted))
		})
		ui.ButtonBase().Key("browser-forward:"+id).Label(tr("Forward")).Disabled(func() bool { b.revision.Get(); return !b.data.CanGoForward }).Style(style.Width(24), style.Height(24)).Tooltip(tr("Forward")).OnClick(func() {
			if b.view != nil {
				b.stopAnnotation()
				b.requestBodyFocus()
				b.view.Page().GoForward()
			}
		}).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(assets.Icon("arrow-right")).Style(style.Width(14), style.Height(14), style.TextColor(p.Muted))
		})
		ui.ButtonBase().Key("browser-reload:"+id).Label(tr("Reload page")).Disabled(func() bool { b.revision.Get(); return b.data.URL == "" && b.file == "" }).Style(style.Width(24), style.Height(24), style.Radius(6)).Tooltip(tr("Reload page")).OnClick(func() {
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
				label := func() string {
					b.revision.Get()
					if b.pageTitle != "" && b.pageTitle != filepath.Base(b.file) {
						return b.file + " — " + b.pageTitle
					}
					return b.file
				}
				// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				address := ui.Text(label).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(p.Muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).TruncateMiddle()
				address.TooltipTruncated()
				return
			}
			// TODO(mygo 1.0): .TextColor(p.Faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(assets.Icon("globe")).Style(style.Width(12), style.Height(12), style.TextColor(p.Faint))
			in := ui.TextInputBase(b.address).
				Placeholder(tr("Enter URL")).
				OnSubmit(func() { s.navigateBrowser(b) }).Key("browser-address:"+id).
				Label(tr("Website address")).Style(style.Grow(1), style.MinWidth(0), style.FontSize(design.TextSize(design.TextBase))).Invalid(func() bool { return addressError() != "" }).Description(addressError).
				OnChange(func() { b.addressError.Set("") })
			if b.focusAddress {
				// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
				in.AutoFocus()
				b.focusAddress = false
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			focused := ui.NewSignal(false)
			in.OnFocus(func(value bool) { focused.Set(value) })
			ui.Show(func() bool { b.revision.Get(); return focused.Get() || b.address.Get() != b.data.URL }, func() {
				ui.ButtonBase().Key("browser-go:"+id).Label(tr("Go to address")).Style(style.Width(18), style.Height(18), style.Radius(4)).OnClick(func() { s.navigateBrowser(b) }).Children(func() {
					// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(assets.Icon("return")).Style(style.Width(12), style.Height(12), style.TextColor(p.Muted))
				})
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
				designsystem.SelectPopup(panel)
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

			ui.DynamicOn(func() bool { b.revision.Get(); return b.annotation != nil }, func(active bool) {
				label := "Annotate an element"
				if active {
					label = "Stop annotating"
				}
				button := ui.ButtonBase().Key("browser-annotate:"+id).Label(tr(label)).Tooltip(tr(label)).Style(style.Width(24), style.Height(24), style.Radius(6)).Disabled(func() bool {
					b.revision.Get()
					return b.view == nil || b.data.Loading || b.data.Error != "" || s.OnAnnotation == nil
				}).OnClick(func() { s.toggleAnnotation(b); b.changed() })
				color := p.Muted
				if active {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					button.Style(style.Background(sourceInk(p.Dark, .1)))
					color = p.Accent
				}
				button.Children(func() {
					// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(assets.Icon("cursor-square")).Style(style.Width(14), style.Height(14), style.TextColor(color))
				})
			})
			ui.ButtonBase().Key("browser-external:"+id).Label(tr("Open in default browser")).Tooltip(tr("Open in default browser")).Disabled(func() bool { b.revision.Get(); return b.data.URL == "" }).Style(style.Width(24), style.Height(24), style.Radius(6)).OnClick(func() { c.OpenURL(b.data.URL) }).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(assets.Icon("arrow-up-right")).Style(style.Width(14), style.Height(14), style.TextColor(p.Muted))
			})
		}
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	ui.Show(func() bool { return addressError() != "" }, func() {
		// TODO(mygo 1.0): .Background(p.Shell) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key("browser-address-error:"+id).Role(ui.RoleAlert).Label(addressError).
			Style(style.Width(style.Fill), style.Padding(5, 8), style.Background(p.Shell)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.Readable(p.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state.problem != "" {
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
				ui.Text(tr("This page could not be loaded.")).Style(style.FontSize(design.TextSize(design.TextLarge)))
				// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(state.problem).Style(style.TextColor(p.Muted), style.MaxWidth(400))
				designsystem.TextButton(tr("Try again"), designsystem.ButtonPlain).OnClick(func() { s.navigateBrowser(b) })
			})
			return
		}
		if state.view != nil {
			b.renderPage()
			return
		}
		ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
			ui.Text(tr("Open a website")).Style(style.FontSize(design.TextSize(design.TextLarge)))
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
		page := b.view.Page()
		frame.Children(func() {
			body := ui.WebView(b.view).Key("browser-page:"+b.data.ID).Style(style.Grow(1), style.Width(style.Fill)).
				OnShortcut(ui.Cmd, ui.KeyEqual, func() { b.zoom = min(b.zoom+.1, 3); page.SetZoomFactor(b.zoom) }).
				OnShortcut(ui.Cmd, ui.KeyMinus, func() { b.zoom = max(b.zoom-.1, .25); page.SetZoomFactor(b.zoom) })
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
	b.stopAnnotation()
	b.address.Set(address)
	b.addressError.Set("")
	b.data.URL = address
	b.data.Error = ""
	b.requestBodyFocus()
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
