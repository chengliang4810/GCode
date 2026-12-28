package workbench

import (
	"sort"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	browserPreviewTime       = 30 * time.Second
	browserPreviewWidth      = 242
	browserPreviewPageHeight = 150
)

func (s *State) browserViewsChanged() {
	if s.browserViews != nil && !s.closed.Load() {
		s.browserViews.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (s *State) touchBrowser(b *browser) {
	if time.Since(b.lastUse) >= browserPreviewTime || b.mounted == 0 && b.parked == 0 && (b.remote || b.automated || b.shared) {
		s.browserViewsChanged()
	}
	b.lastUse = time.Now()
	if b.view != nil && b.view.Page().IsSuspended() {
		b.view.Page().Resume()
		b.view.Page().SetMemoryTarget(mygo.MemoryNormal)
	}
}

func (s *State) releaseDeletedBrowsers(next contracts.Snapshot) {
	for _, b := range s.browsers {
		if b.owner == "" || !b.automated && !b.remote && !b.shared {
			continue
		}
		if s.snapshot.SessionIndex(b.owner) >= 0 && next.SessionIndex(b.owner) < 0 {
			s.removeControlledPage(b)
		}
	}
}

// BrowserOverlays keeps recently used task pages painted when the containing
// workspace is unmounted. An invisible web view has no input or accessibility
// surface, including while another conversation is in front.
func (s *State) BrowserOverlays(inChat bool) {
	if s.browserViews == nil || s.win == nil {
		return
	}
	c := ui.Current()
	var rest func()
	var stop func()
	rest = func() {
		if !s.closed.Load() {
			s.restBackgroundBrowsers()
			stop = c.After(time.Minute, rest)
		}
	}
	stop = c.After(time.Minute, rest)
	ui.OnCleanup(func() { stop() })
	ui.DynamicOn(s.browserViews.Get, func(uint64) {
		if s.closed.Load() {
			return
		}
		limit := 4
		var personal *browser
		if b := s.browsers[s.browserPreviewID]; inChat && b.personalEnvironment() &&
			b.owner == s.scopeID && b.view != nil && b.mounted == 0 {
			personal = b
			limit--
			s.browserMiniature(b)
		}
		var pages []*browser
		for _, b := range s.browsers {
			if b != personal && b.view != nil && b.mounted == 0 && (b.automated || b.remote || b.shared) && time.Since(b.lastUse) < browserPreviewTime {
				pages = append(pages, b)
			}
		}
		if len(pages) == 0 {
			return
		}
		sort.Slice(pages, func(i, j int) bool { return pages[i].lastUse.After(pages[j].lastUse) })
		// Limit continuously painted background views. An operation on a
		// parked-out page moves it to the front of this list.
		pages = pages[:min(limit, len(pages))]
		ttl := browserPreviewTime - time.Since(pages[len(pages)-1].lastUse)
		ui.OnCleanup(c.After(max(ttl, time.Second), s.browserViewsChanged))
		for _, b := range pages {
			if personal == nil && inChat && b.automated && b.owner == s.scopeID && time.Now().After(b.hidePIPUntil) {
				ui.DynamicOn(func() bool { b.revision.Get(); return b.paused }, func(paused bool) {
					if paused {
						b.backgroundView(0, 1)
						return
					}
					s.browserMiniature(b)
				})
				continue
			}
			b.backgroundView(0, 1)
		}
	})
}

func (b *browser) backgroundView(opacity, scale float32) {
	b.parked++
	ui.OnCleanup(func() { b.parked-- })
	ui.Box().Key("browser-parked:"+b.data.ID).PassThrough(true).IgnoreInput(true).AccessHidden(true).
		Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Width(1024), style.Height(640),
			style.Origin(0, 0), style.Scale(scale), style.Opacity(opacity)).Children(func() {
		ui.WebView(b.view).Style(style.Width(style.Fill), style.Height(style.Fill))
	})
}

func (s *State) browserMiniature(b *browser) {
	p := s.palette()
	icon, label := "globe", "Show browser tab"
	if b.automated {
		icon, label = "bot", "Show Agent browser"
	}
	show := func() {
		if s.browsers[b.data.ID] == b && b.owner == s.scopeID {
			if s.browserPreviewID == b.data.ID {
				s.browserPreviewID = ""
			}
			s.choose("browser", b.data.ID, b.data.Title)
		}
	}
	panel := ui.Column().Key("browser-preview:"+b.data.ID).
		Style(style.Width(browserPreviewWidth), style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(10), style.Overflow(style.Clip), style.Background(p.Shell))
	panel.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(2, 4), style.Gap(4)).Children(func() {
			browserActionButton(b, "show-page", icon, label).OnClick(show)
			grip := ui.Column().Key("browser-preview-grip:"+b.data.ID).Label(tr("Move browser preview")).
				Style(style.Grow(1), style.MinWidth(0), style.AlignSelf(style.Stretch), style.Justify(style.Center))
			b.bindPreviewGrip(panel, grip)
			grip.Children(func() {
				ui.Text(func() string { b.revision.Get(); return b.data.Title }).Style(style.Width(style.Fill),
					style.SingleLine(true), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(p.Muted)).TruncateMiddle()
			})
			browserActionButton(b, "hide-preview", "close", "Hide browser preview").OnClick(func() {
				if b.automated {
					b.hidePIPUntil = time.Now().Add(10 * time.Minute)
				} else if s.browserPreviewID == b.data.ID {
					s.browserPreviewID = ""
				}
				s.browserViewsChanged()
			})
		})
		ui.Box().Key("browser-preview-page:"+b.data.ID).Label(tr(label)).Role(ui.RoleButton).
			OnClick(show).Style(style.Width(style.Fill), style.Height(browserPreviewPageHeight), style.Overflow(style.Clip)).Children(func() {
			b.backgroundView(1, browserPreviewPageHeight/640.0)
		})
	})
}

// Keep the position relative to the available space across resizes and remounts.
func (b *browser) bindPreviewGrip(panel, grip ui.Element) {
	if b.previewAnchor == nil {
		b.previewAnchor = ui.NewSignal(ui.Point{X: 1})
	}
	anchor := b.previewAnchor
	window, size := ui.Current().Size(), panel.Size()
	// Size is zero until the first layout. Keep the grip on screen in that frame.
	minHeight := browserPreviewPageHeight + design.Controls().InlineIconButtonSize + 6
	travel := func() ui.Rect {
		w := window.Get()
		dx, dy := max(0, w.Width-browserPreviewWidth), max(0, w.Height-max(minHeight, size.Get().Height))
		left, top := min(16, dx/2), min(54, max(0, dy-16))
		return ui.Rect{X: left, Y: top, W: dx - 2*left, H: max(0, dy-16-top)}
	}
	panel.Style(style.Position(style.Absolute),
		style.Left(func() float32 { r := travel(); return r.X + r.W*anchor.Get().X }),
		style.Top(func() float32 { r := travel(); return r.Y + r.H*anchor.Get().Y }))
	held := ui.NewSignal(false)
	var start, origin ui.Point
	grip.Style(style.Cursor(func() style.CursorShape {
		if held.Get() {
			return style.CursorGrabbing
		}
		return style.CursorGrab
	})).OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			if e.Button != 0 {
				return
			}
			if e.Clicks == 2 {
				anchor.Set(ui.Point{X: 1})
				return
			}
			start, origin = e.Window, anchor.Peek()
			held.Set(true)
		case ui.PointerMove:
			if !held.Peek() {
				return
			}
			r, next := travel(), origin
			if r.W > 0 {
				next.X = max(0, min(1, origin.X+(e.Window.X-start.X)/r.W))
			}
			if r.H > 0 {
				next.Y = max(0, min(1, origin.Y+(e.Window.Y-start.Y)/r.H))
			}
			anchor.Set(next)
		case ui.PointerRelease, ui.PointerCancel:
			held.Set(false)
		}
	})
}

func (s *State) restBackgroundBrowsers() {
	for _, b := range s.browsers {
		if b.mounted == 0 && b.parked == 0 && b.view != nil && !b.data.Loading && b.file == "" && !b.pinned && !b.paused && !b.shared && time.Since(b.lastUse) > 5*time.Minute {
			if p := b.view.Page(); !p.IsSuspended() && !p.IsAudible() {
				p.Suspend(func(err error) {
					if err == nil && b.view != nil && b.view.Page() == p {
						if b.mounted > 0 || time.Since(b.lastUse) < 5*time.Minute {
							p.Resume()
						} else {
							p.SetMemoryTarget(mygo.MemoryLow)
						}
					}
				})
			}
		}
	}
}
