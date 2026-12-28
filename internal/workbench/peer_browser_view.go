package workbench

import (
	"math"
	"strings"

	"gcode/internal/assets"
	web "gcode/internal/browser"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func peerButton(key, icon, label string) ui.Element {
	return designsystem.InlineIconButton(tr(label)).Key("host-browser-" + key).Children(func() {
		size := design.Controls().IconSize
		ui.Icon(assets.Icon(icon)).Style(style.Width(size), style.Height(size))
	})
}

func (v *peerBrowser) view() {
	root := ui.Column().Key("host-browser-pane").Label(tr("Remote browser")).
		Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Fill))
	root.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(4, 6), style.Gap(2), style.Align(style.Center)).Children(func() {
			v.pageList()
			disabled := func() bool { return v.busy.Get() || v.current.Get().ID == "" }
			peerButton("back", "arrow-left", "Back").Disabled(func() bool { return disabled() || !v.current.Get().CanGoBack }).
				OnClick(func() { v.control(v.current.Peek().ID, web.Back) })
			peerButton("forward", "arrow-right", "Forward").Disabled(func() bool { return disabled() || !v.current.Get().CanGoForward }).
				OnClick(func() { v.control(v.current.Peek().ID, web.Forward) })
			ui.DynamicOn(func() bool { return v.current.Get().Loading }, func(loading bool) {
				if loading {
					peerButton("stop", "stop", "Stop loading").Disabled(disabled).OnClick(func() { v.control(v.current.Peek().ID, web.Stop) })
					return
				}
				peerButton("reload", "refresh", "Reload page").Disabled(disabled).OnClick(func() { v.control(v.current.Peek().ID, web.Reload) })
			})
			title := ui.Text(func() string {
				return strings.TrimSpace(v.current.Get().Title)
			}).Key("host-browser-title").Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).TruncateMiddle()
			title.TooltipTruncated()
			ui.DynamicOn(func() int {
				tab := v.current.Get()
				if !tab.Automated {
					return 0
				}
				if tab.Paused {
					return 2
				}
				return 1
			}, func(mode int) {
				switch mode {
				case 1:
					peerButton("takeover", "bot", "Take control from Agent").Disabled(disabled).OnClick(func() { v.control(v.current.Peek().ID, web.TakeOver) })
				case 2:
					peerButton("release", "cursor", "Return control to Agent").Disabled(disabled).OnClick(func() { v.control(v.current.Peek().ID, web.Release) })
				}
			})
			peerButton("close", "close", "Close remote tab").Disabled(func() bool { return disabled() || v.current.Get().Pinned }).
				OnClick(func() { v.control(v.current.Peek().ID, web.Close) })
		})
		ui.Row().Style(style.Width(style.Fill), style.Padding(0, 6, 6), style.Align(style.Center), style.Gap(2)).Children(func() {
			submit := func() {
				tab := v.current.Peek()
				id := tab.ID
				if tab.Pinned {
					id = ""
				}
				v.open(id, v.address.Peek())
			}
			label := tr("Website address")
			field := designsystem.TextInputSignal(v.address).Placeholder(tr("Enter URL")).OnSubmit(submit)
			field.Key("host-browser-address").Label(label).Style(style.Grow(1), style.MinWidth(0))
			selectAddress := func() { field.Focus(); field.SetTextSelection(0, math.MaxInt) }
			root.OnShortcut(ui.Cmd, ui.KeyL, selectAddress)
			disabled := func() bool { return v.busy.Get() || strings.TrimSpace(v.address.Get()) == "" }
			peerButton("go", "return", "Go to address").Disabled(disabled).OnClick(submit)
			peerButton("new", "plus", "Open in new remote tab").Disabled(disabled).OnClick(func() { v.open("", v.address.Peek()) })
		})
		v.viewport()
		ui.Row().Style(style.Width(style.Fill), style.Padding(6), style.Gap(2), style.Align(style.Center)).Children(func() {
			send := func() {
				if !v.fresh.Peek() || v.text.Peek() == "" {
					return
				}
				v.input(web.Input{Kind: "type", Text: v.text.Peek()})
			}
			label := tr("Page input")
			entry := designsystem.TextInputSignal(v.text).Placeholder(label).OnSubmit(send)
			entry.Key("host-browser-text").Label(label).Style(style.Grow(1), style.MinWidth(0)).
				Disabled(func() bool { return v.image.Get() == nil })
			peerButton("send", "arrow-up", "Send text to page").Disabled(func() bool { return !v.fresh.Get() || v.text.Get() == "" }).OnClick(send)
			peerButton("enter", "return", "Send Enter to page").Disabled(func() bool { return !v.fresh.Get() }).OnClick(func() { v.input(web.Input{Kind: "key", Key: "Enter"}) })
		})
	})
}

func (v *peerBrowser) pageList() {
	trigger := peerButton("tabs", "list", "Remote tabs").Disabled(func() bool { return v.busy.Get() || len(v.tabs.Get()) == 0 })
	menu := trigger.MenuBase(ui.NewSignal(false))
	menu.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel, trigger)
		ui.DynamicOn(func() string { return v.current.Get().ID }, func(id string) {
			ui.List(v.tabs.Get, func(t web.Tab) string { return t.ID }, func(t web.Tab, _ ui.ListRow) {
				label := strings.TrimSpace(t.Title)
				if label == "" {
					label = t.URL
				}
				if label == "" {
					label = tr("Browser")
				}
				item := menu.Item().Role(ui.RoleMenuItemRadio).Key("host-browser-tab:" + t.ID).Label(label).Checked(t.ID == id)
				designsystem.SelectItem(item).OnClick(func() { v.control(t.ID, web.Select) }).Children(func() {
					size := design.Controls().IconSize
					ui.Box().Style(style.Width(size), style.Height(size)).Children(func() {
						if t.ID == id {
							ui.Icon(assets.Icon("check")).Style(style.Width(size), style.Height(size))
						}
					})
					ui.Text(label).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).TruncateMiddle().TooltipTruncated()
				})
			}).Style(style.MaxHeight(280), style.Width(244))
		})
	})
}

func peerPagePoint(width, height, iw, ih, x, y float32) (web.Input, float32, float32, bool) {
	if min(width, height, iw, ih) <= 0 {
		return web.Input{}, 0, 0, false
	}
	scale := min(width/iw, height/ih)
	w, h := iw*scale, ih*scale
	u, v := (x-(width-w)/2)/w, (y-(height-h)/2)/h
	if u < 0 || u > 1 || v < 0 || v > 1 {
		return web.Input{}, 0, 0, false
	}
	return web.Input{X: float64(u), Y: float64(v)}, w, h, true
}

func (v *peerBrowser) viewport() {
	p := v.owner.palette()
	panel := ui.Box().Key("host-browser-viewport").Label(tr("Remote web page")).Focusable().
		Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Overflow(style.Clip), style.Background(p.Shell))
	size := panel.Size()
	point := func(x, y float32) (web.Input, float32, float32, bool) {
		image := v.image.Peek()
		if image == nil {
			return web.Input{}, 0, 0, false
		}
		w, h := image.Size()
		r := size.Get()
		return peerPagePoint(r.Width, r.Height, float32(w), float32(h), x, y)
	}
	var pressed web.Tab
	panel.OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			pressed = web.Tab{}
			if e.Button == 0 && v.fresh.Peek() {
				panel.Focus()
				pressed = v.current.Peek()
			}
		case ui.PointerCancel:
			pressed = web.Tab{}
		case ui.PointerRelease:
			original := pressed
			pressed = web.Tab{}
			if e.Button == 0 && samePeerPage(original, v.current.Peek()) {
				if in, _, _, ok := point(e.X, e.Y); ok {
					in.Kind = "click"
					v.input(in)
				}
			}
		}
	}).OnScroll(func(e ui.ScrollEvent) bool {
		in, w, h, ok := point(e.X, e.Y)
		if !ok || e.Mods != 0 {
			return false
		}
		in.Kind = "scroll"
		in.DX, in.DY = float64(e.DX/w), float64(e.DY/h)
		v.input(in)
		return true
	}).OnKey(func(e ui.KeyEvent) bool {
		if e.Mods != 0 || !v.fresh.Peek() {
			return false
		}
		key := peerKeys[e.Key]
		if key == "" {
			return false
		}
		v.input(web.Input{Kind: "key", Key: key})
		return true
	})
	panel.Children(func() {
		ui.Image(func() ui.ImageSource { return v.image.Get() }).Fit(ui.Contain).PassThrough(true).
			Style(style.Width(style.Fill), style.Height(style.Fill))
		ui.Show(func() bool { return v.image.Get() == nil }, func() {
			ui.Column().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Width(style.Fill), style.Height(style.Fill),
				style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(12)).Children(func() {
				ui.Text(func() string {
					if err := v.problem.Get(); err != "" {
						return err
					}
					tab := v.current.Get()
					if tab.Error != "" {
						return tr("This page could not be loaded.")
					}
					if tab.ID != "" || v.busy.Get() {
						return tr("Loading…")
					}
					return tr("Open a website")
				}).Key("host-browser-status").Style(style.TextColor(p.Muted), style.Shrink(1))
				ui.Show(func() bool { return v.problem.Get() != "" }, func() {
					designsystem.TextButton(tr("Try again"), designsystem.ButtonPlain).Key("host-browser-retry").OnClick(v.refresh)
				})
			})
		})
	})
}

var peerKeys = map[ui.Key]string{
	ui.KeyEnter: "Enter", ui.KeyBackspace: "Backspace", ui.KeyDelete: "Delete", ui.KeyEscape: "Escape", ui.KeySpace: "Space",
	ui.KeyLeft: "ArrowLeft", ui.KeyRight: "ArrowRight", ui.KeyUp: "ArrowUp", ui.KeyDown: "ArrowDown",
	ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown",
}
