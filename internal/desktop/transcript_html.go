package desktop

import (
	"context"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/htmlrender"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) transcriptHTML(title string, file contracts.Attachment) {
	win, dark := a.win, a.palette.Dark
	reader, ok := a.service.(contracts.ResourceService)
	available := ok && win != nil && mygo.WebViewAvailable()
	height := ui.NewSignal(float32(htmlrender.ClampHeight(file.Height)))
	previewHeight := ui.NewSignal(height.Peek())
	expanded := ui.NewSignal(false)
	reload := ui.NewSignal(0)
	view := ui.NewSignal[*mygo.WebView](nil)
	failed := ui.NewSignal(!available)
	key := "html-render:" + file.ID
	titleLabel := func() {
		ui.Text(title).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500)).TooltipTruncated()
	}
	ui.Row().Key(key).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(design.SpaceXS)).Children(func() {
		titleLabel()
		iconButton("refresh", tr("Reload page")).Key(key + ":reload").Disabled(!available).OnClick(func() {
			expanded.Set(false)
			failed.Set(false)
			view.Set(nil)
			reload.Set(reload.Peek() + 1)
		})
		iconButton("arrow-up-right", tr("Expand visual")).Key(key + ":expand").Disabled(func() bool { return view.Get() == nil }).OnClick(func() {
			previewHeight.Set(height.Peek())
			expanded.Set(true)
		})
	})
	ui.DynamicOn(reload.Get, func(_ int) {
		if !available {
			return
		}
		ctx, cancel := context.WithCancel(a.ctx)
		var web *mygo.WebView
		dispose := func() {
			cancel()
			if web != nil {
				web.Destroy()
				web = nil
			}
		}
		ui.OnCleanup(dispose)
		go func() {
			data, err := reader.ReadResource(ctx, file.AssetRef)
			var page string
			if err == nil {
				page, err = htmlrender.Document(string(data), dark)
			}
			if ctx.Err() != nil {
				return
			}
			win.Update(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					failed.Set(true)
					return
				}
				web, err = win.NewWebView(mygo.WebViewOptions{
					Page:              mygo.PageOptions{Untrusted: true, Session: mygo.NewEphemeralSession()},
					ScrollToContainer: true,
				})
				if err != nil {
					failed.Set(true)
					return
				}
				fail := func() {
					win.Update(func() {
						if ctx.Err() == nil {
							view.Set(nil)
							failed.Set(true)
							expanded.Set(false)
							dispose()
						}
					})
				}
				pageView := web.Page()
				pageView.OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
				pageView.OnDidFailLoad(func(*mygo.LoadError) { fail() })
				pageView.OnRenderProcessGone(func(string) { fail() })
				pageView.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
					e.PreventDefault()
					size, valid := htmlrender.ParseSize(e.Title)
					if !valid {
						return
					}
					win.Update(func() {
						if ctx.Err() == nil && !failed.Peek() {
							target := height
							if expanded.Peek() {
								target = previewHeight
							}
							target.Set(float32(htmlrender.ClampHeight(size.Height)))
						}
					})
				})
				view.Set(web)
				pageView.LoadHTML(page, "")
			})
		}()
	})
	draw := func(web *mygo.WebView, h *ui.Signal[float32]) {
		ui.WebView(web).Key(key+":page").Label(title).Style(s.Width(s.Fill), s.Height(h.Get), s.NoShrink(true))
	}
	ui.Dynamic(func() {
		inPreview := expanded.Get()
		if web := view.Get(); web != nil && !inPreview {
			draw(web, height)
			return
		}
		unavailable := failed.Get()
		ui.Column().Style(s.Width(s.Fill), s.Height(height.Get), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if unavailable {
				ui.Text(tr("Visual unavailable")).Style(s.TextColor(a.palette.Muted))
			} else if !inPreview {
				ui.Spinner()
			}
		})
	})
	size := ui.Current().Size()
	designsystem.MediaPreview(expanded, a.palette, func(panel ui.Element) {
		closePreview := func() { expanded.Set(false) }
		panel.Label(title).OnShortcut(0, ui.KeyEscape, closePreview).Style(
			s.Width(func() float32 { return max(1, size.Get().Width-64) }),
			s.Height(func() float32 { return max(1, size.Get().Height-64) }))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(design.SpaceSM)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				titleLabel()
				iconButton("close", tr("Close")).Key(key + ":close").OnClick(closePreview)
			})
			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				if web := view.Peek(); web != nil {
					draw(web, previewHeight)
				}
			})
		})
	})
}
