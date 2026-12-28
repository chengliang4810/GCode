package workbench

import (
	"fmt"
	"math"
	"strings"

	"gcode/internal/assets"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type browserActions struct {
	menu, console, finding *ui.Signal[bool]
	findFocus              *ui.Signal[uint64]
	query, matches         *ui.Signal[string]
	searching              bool
	pending                *mygo.FindOptions
	picking                bool
	downloads              *ui.Signal[[]*browserDownload]
}

func (b *browser) actionState() *browserActions {
	if b.actions == nil {
		b.actions = &browserActions{
			menu: ui.NewSignal(false), console: ui.NewSignal(false), finding: ui.NewSignal(false),
			findFocus: ui.NewSignal(uint64(0)),
			query:     ui.NewSignal(""), matches: ui.NewSignal(""),
			downloads: ui.NewSignalFunc([]*browserDownload(nil), nil),
		}
	}
	return b.actions
}

func (s *State) localBrowserActive(b *browser) bool {
	return !s.closed.Load() && b.personalEnvironment() && s.browsers[b.data.ID] == b &&
		s.ActiveKind() == "browser" && s.tabs[s.active].id == b.data.ID
}

func browserActionButton(b *browser, key, icon, label string) ui.Element {
	return designsystem.InlineIconButton(tr(label)).Key("browser-" + key + ":" + b.data.ID).Children(func() {
		size := design.Controls().IconSize
		ui.Icon(assets.Icon(icon)).Style(style.Width(size), style.Height(size))
	})
}

func (s *State) browserMoreButton(b *browser) {
	a := b.actionState()
	menu := browserActionButton(b, "more", "more-horizontal", "Browser actions").Disabled(func() bool {
		b.revision.Get()
		return b.automated || b.remote
	}).MenuBase(a.menu)
	menu.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel, menu.Trigger)
		view := b.view
		unavailable := func() bool {
			b.revision.Get()
			return view == nil || b.view != view || b.remote || b.automated
		}
		item := func(key, label string, run func()) {
			label = tr(label)
			designsystem.SelectItem(menu.Item()).Key("browser-" + key + ":" + b.data.ID).Label(label).
				Disabled(unavailable).Children(func() { ui.Text(label) }).OnClick(func() {
				if s.localBrowserActive(b) && !unavailable() {
					run()
				}
			})
		}
		item("find", "Find in page", b.openFind)
		if s.OnCloseSurface != nil {
			item("preview", "Show in floating preview", func() {
				s.browserPreviewID = b.data.ID
				s.OnCloseSurface()
				s.browserViewsChanged()
			})
		}
		s.browserShareItem(b, item)
		s.browserReferenceItems(b, item)
		item("hard-reload", "Reload without cache", b.reloadWithoutCache)
		menu.Group(func(row ui.Element) {
			row.Label(tr("Page zoom")).Style(style.Justify(style.SpaceBetween), style.Align(style.Center))
			zoom := func(key, label string, delta int) {
				designsystem.SelectItem(menu.Item().KeepOpen()).Key("browser-" + key + ":" + b.data.ID).
					Label(tr(label)).Tooltip(tr(label)).Disabled(unavailable).Children(func() {
					switch delta {
					case 0:
						ui.Text(func() string { b.revision.Get(); return fmt.Sprintf("%.0f%%", b.zoom*100) })
					case -10:
						ui.Text("−")
					default:
						ui.Text("+")
					}
				}).OnClick(func() {
					if !s.localBrowserActive(b) || unavailable() {
						return
					}
					b.adjustZoom(delta)
				})
			}
			zoom("zoom-out", "Zoom out", -10)
			zoom("zoom-reset", "Reset zoom", 0)
			zoom("zoom-in", "Zoom in", 10)
		})
		muted := view != nil && view.Page().IsAudioMuted()
		sound := "Mute tab"
		if muted {
			sound = "Unmute tab"
		}
		item("mute", sound, func() { view.Page().SetAudioMuted(!muted) })
		if !b.shared {
			item("pdf", "Export as PDF", func() { s.exportBrowserPage(b, "pdf") })
			item("screenshot", "Save page screenshot", func() { s.exportBrowserPage(b, "png") })
			item("devtools", "Developer tools", func() { view.Page().OpenDevTools() })
		}
		item("console", "Page console", func() { a.console.Set(!a.console.Peek()) })
	})
}

func (b *browser) reloadWithoutCache() {
	if b.view == nil || !b.personalEnvironment() {
		return
	}
	b.stopAnnotation()
	b.requestBodyFocus()
	b.data.Error = ""
	b.startLoad()
	b.view.Page().ReloadIgnoringCache()
	b.changed()
}

func (b *browser) adjustZoom(delta int) {
	if b.view == nil {
		return
	}
	b.stopAnnotation()
	b.zoom = browserZoom(b.zoom, delta)
	b.view.Page().SetZoomFactor(b.zoom)
	b.changed()
}

func browserZoom(current float64, delta int) float64 {
	if delta == 0 {
		return 1
	}
	return min(300, max(25, math.Round(current*100)+float64(delta))) / 100
}

func (s *State) browserActionRows(b *browser) {
	if !b.personalEnvironment() {
		return
	}
	a := b.actionState()
	ui.Show(func() bool {
		b.revision.Get()
		return !b.remote && !b.automated
	}, func() {
		ui.Show(a.finding.Get, func() { s.browserFindRow(b) })
		b.translationRow()
		ui.Show(a.console.Get, func() {
			ui.DynamicOn(func() *mygo.WebView { b.revision.Get(); return b.view }, func(view *mygo.WebView) {
				if view == nil {
					return
				}
				// Read the shared buffer after the page's console listeners have run.
				pending := false
				ui.OnCleanup(view.Page().OnConsoleMessage(func(mygo.ConsoleMessage) {
					if pending {
						return
					}
					pending = true
					s.win.Update(func() {
						pending = false
						if b.view == view && a.console.Peek() && !s.closed.Load() {
							b.changed()
						}
					})
				}))
			})
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(0, 8)).Children(func() {
				ui.Text(tr("Page console")).Style(style.Grow(1))
				browserActionButton(b, "console-clear", "trash-bin-minimalistic", "Clear console").OnClick(func() {
					b.console = nil
					b.changed()
				})
				browserActionButton(b, "console-close", "close", "Close console").OnClick(func() { a.console.Set(false) })
			})
			ui.ScrollView().Key("browser-console-output:"+b.data.ID).
				Style(style.Width(style.Fill), style.Height(120), style.Padding(0, 8)).Children(func() {
				ui.Text(func() string {
					b.revision.Get()
					if len(b.console) == 0 {
						return tr("No console messages")
					}
					return strings.Join(b.console, "\n")
				}).Style(style.Width(style.Fill)).Selectable()
			})
		})
		s.browserDownloadRows(b)
	})
}

func (b *browser) openFind() {
	if b.view == nil || !b.personalEnvironment() {
		return
	}
	b.stopAnnotation()
	a := b.actionState()
	if a.finding.Peek() {
		a.findFocus.Update(func(v uint64) uint64 { return v + 1 })
	} else {
		a.finding.Set(true)
	}
}

func (s *State) closeBrowserFind(b *browser) {
	a := b.actionState()
	a.finding.Set(false)
	a.query.Set("")
	s.findBrowserText(b, mygo.FindOptions{})
	b.requestBodyFocus()
}

func (s *State) browserFindRow(b *browser) {
	a, p := b.actionState(), s.palette()
	next := func() { s.findBrowserText(b, mygo.FindOptions{FindNext: true}) }
	previous := func() { s.findBrowserText(b, mygo.FindOptions{FindNext: true, Backward: true}) }
	designsystem.SearchHeader(p.Border, p.Muted, func() {
		label := tr("Find in page")
		in := designsystem.SearchSignalInput(a.query).Placeholder(label).
			OnChange(func() { s.findBrowserText(b, mygo.FindOptions{}) }).OnSubmit(next)
		in.Key("browser-find-input:" + b.data.ID).Label(label)
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEnter && k.Mods == ui.Shift {
				previous()
				return true
			}
			return false
		})
		in.AutoFocus()
		ui.Watch(a.findFocus.Get, func(_, _ uint64) {
			in.Focus()
			in.SetTextSelection(0, math.MaxInt)
		})
		ui.Text(a.matches.Get).Style(style.SingleLine(true), style.TextColor(p.Muted))
		empty := func() bool { return a.query.Get() == "" }
		browserActionButton(b, "find-prev", "arrow-up", "Previous match").Disabled(empty).OnClick(previous)
		browserActionButton(b, "find-next", "arrow-down", "Next match").Disabled(empty).OnClick(next)
		browserActionButton(b, "find-close", "close", "Close search").OnClick(func() { s.closeBrowserFind(b) })
	})
}

// FindInPage changes the page highlights. Serialize calls and keep only the latest
// query while a previous call is waiting for the web view.
func (s *State) findBrowserText(b *browser, opts mygo.FindOptions) {
	a, view := b.actionState(), b.view
	query := a.query.Peek()
	if !opts.FindNext {
		a.matches.Set("")
	}
	if view == nil || b.remote || b.automated {
		return
	}
	if a.searching {
		a.pending = &opts
		return
	}
	page := view.Page()
	if query == "" {
		page.StopFindInPage()
		return
	}
	a.searching = true
	go func() {
		result, err := page.FindInPage(query, opts)
		s.win.Update(func() {
			a.searching = false
			pending := a.pending
			a.pending = nil
			if s.closed.Load() || s.browsers[b.data.ID] != b || b.view != view || b.remote || b.automated {
				return
			}
			if pending != nil {
				s.findBrowserText(b, *pending)
				return
			}
			if err != nil {
				s.reportLinkError(err)
				return
			}
			a.matches.Set(fmt.Sprintf("%d/%d", result.Active, result.Matches))
		})
	}()
}
