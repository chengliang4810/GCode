package workbench

import (
	"math"
	"strings"
	"time"

	"gcode/internal/assets"
	"gcode/internal/design"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type tabDrag struct{ Kind, ID string }

const (
	minTabWidth  float32 = 112
	maxTabWidth  float32 = 240
	tabPadding   float32 = 4
	tabGap       float32 = 3
	tabIconSlot  float32 = 18
	tabCloseSlot float32 = 18
)

func (s *State) syncAppearance() {
	c := ui.Current()
	s.systemDark = c.Theme().Dark
	for _, terminal := range s.terminals {
		s.configureTerminal(terminal)
	}
}

// reduceMotion is the workspace's copy of the app's shared motion guard: an
// appearance setting that asks for less motion, a window paused in the
// background, or an explicit preference, and otherwise the desktop's own
// setting. The workspace reads the settings it is given rather than importing
// the desktop package.
func (s *State) reduceMotion() bool {
	c := ui.Current()
	appearance := s.snapshot.Settings.Appearance
	if appearance.ReduceMotion {
		return true
	}
	if appearance.PauseInBackground && s.win != nil && !s.win.IsFocused() {
		return true
	}
	switch strings.ToLower(appearance.MotionPreference) {
	case "reduced", "reduce", "on":
		return true
	case "full", "off":
		return false
	default:
		return c.Preferences().ReduceMotion
	}
}

// TabStrip uses the official TabsBase focus and keyboard model inside a native
// horizontal scroller. File chips grow to fit their title up to a width limit.
func (s *State) TabStrip(expanded bool) {
	// Consume only the request this pass can render. A synchronous menu
	// choice below may select a new tab after the chips were already built;
	// that request belongs to the next build pass.
	c := ui.Current()
	reveal := s.revealTab
	s.revealTab = false
	s.syncAppearance()
	p := s.palette()
	reduceMotion := s.reduceMotion()
	fontSize := design.TextSize(design.TextBase)
	tips := s.tabTooltip.begin(s.scopeID, len(s.tabs))
	// shell/tabs.rs supplies one 4px top inset over the transparent titlebar;
	// its fixed expand button follows the scrolling chips and add-tab button.
	ui.Row().Key("workspace-tabs:"+s.scopeID).Label(tr("Workspace tabs")).Style(style.Width(style.Fill), style.Height(38), style.NoShrink(true), style.Gap(4), style.Padding(4, 4, 0, 8), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
		scroller := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Gap(4)).Label(tr("Scroll workspace tabs")).TrackScroll(&s.tabScroll).Scrollbars(false)
		// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
		if design.Glass(p, s.snapshot.Settings.Appearance.Surface, c.Vibrancy()).A == 255 {
			// TrackScroll commits these plain values during layout. Read them
			// at paint time so a MaxX-only change cannot leave a stale fade
			// while the window is idle; no additional frame is needed.
			scroll := &s.tabScroll
			background := p.Shell
			scroller.DrawOver(func(painter *ui.Painter, r ui.Rect) {
				paintTabStripFades(painter, r, background, scroll.X > 1, scroll.X < scroll.MaxX-1)
			})
		}
		scroller.Children(func() {
			// TODO(mygo 1.0): ui.TabsBase takes a signal in 1.0, not a pointer: keep s.active in a *ui.Signal and pass it
			parts := ui.TabsBase(&s.active)
			var moveFrom, moveTo tabDrag
			move := false
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			parts.List.Gap(4).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, tab := range s.tabs {
					title := s.tabTitle(tab)
					// TODO(mygo 1.0): a ui.Span has no Lang in 1.0: set Lang on the RichText, which its runs take
					// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
					textWidth, _ := c.MeasureText(0, ui.Span{
						Text: title, Lang: c.Locale(), Style: style.Of(style.FontSize(fontSize), style.FontFeatures(design.ReferenceFontFeatures())),
					})
					const chromeWidth = 2*tabPadding + 2*tabGap + tabIconSlot + tabCloseSlot
					width := min(maxTabWidth, max(minTabWidth, float32(math.Ceil(float64(textWidth)))+chromeWidth))
					// Keep close beside the semantic tab: MyGo treats tabs as
					// accessibility leaves and would hide a nested button.
					// TODO(mygo 1.0): .Size(width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					slot := ui.Box().Key("workspace-tab-slot:"+tab.kind+":"+tab.id).Style(style.Width(width), style.Height(24), style.NoShrink(true))
					slot.Children(func() {
						// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
						c.Key(tab.kind + ":" + tab.id)
						detail := s.tabDetail(tab)
						// TODO(mygo 1.0): .Tab() takes no index in 1.0: the first call makes tab 0, the next tab 1, so call it in their order (it was i)
						// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
						// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
						// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
						// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
						// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
						chip := parts.Tab().Label(title).Description(detail).Width(width).Height(24).Padding(0, tabPadding).Gap(tabGap).Radius(6).Drag(tabDrag{tab.kind, tab.id}).OnClick(func() { s.selectTab(i) })
						s.tabObserver.bind("chip", tab.id, chip)
						if detail == title && textWidth <= width-chromeWidth {
							detail = ""
						}
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						s.tabTooltip.observe(&tips, i, false, detail, chip, slot.Hovered())
						selected := i == s.active
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						if selected || slot.Hovered() {
							dark := p.Dark
							chip.Draw(func(painter *ui.Painter, r ui.Rect) {
								paintTabChipWash(painter, r, dark, selected)
							})
						}
						if selected && reveal {
							chip.ScrollIntoView()
						}
						// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
						if dragged, ok := ui.Drop[tabDrag](chip); ok {
							moveFrom, moveTo, move = dragged, tabDrag{tab.kind, tab.id}, true
						}
						chip.ContextMenu(func(menu *ui.Menu) {
							menu.Item(tr("Close tab")).OnClick(func() {
								s.closeTab(i)
							})
							menu.Item(tr("Close other tabs")).Disabled(len(s.tabs) < 2).OnClick(func() {
								s.closeOtherTabs(tab)
							})
						})
						chip.Children(func() {
							ui.Box().Style(style.Width(tabIconSlot), style.Height(tabIconSlot), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								if tab.kind == "file" && s.documents[tab.id] != nil {
									icon := ui.Image(sourceFileIcon(s.documents[tab.id].file, false, p.Dark)).Style(style.Width(14), style.Height(14))
									if !selected {
										// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
										icon.Style(ui.LiveOpacity(.78))
									}
								} else {
									// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									icon := ui.Icon(assets.Icon(tabIcon(tab.kind))).Style(style.Width(12), style.Height(12), style.TextColor(p.Muted))
									if !selected {
										// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
										icon.Style(ui.LiveOpacity(.7))
									}
								}
							})
							color := p.Muted
							if selected {
								color = p.Text
							}
							// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(title).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.FontSize(fontSize), style.TextColor(color)).TruncateMiddle()
							ui.Box().Style(style.Width(tabCloseSlot), style.NoShrink(true))
						})
						close := ui.ButtonBase().Key("workspace-close:"+tab.kind+":"+tab.id).Label(tr("Close tab ")+title).Description(tr("Close tab")).Style(style.Position(style.Absolute), style.Right(tabPadding), style.Top(3), style.Width(tabCloseSlot), style.Height(tabCloseSlot), style.Radius(4)).OnClick(func() { s.closeTab(i) })
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						s.tabTooltip.observe(&tips, i, true, tr("Close tab"), close, close.Hovered())
						close.Children(func() {
							// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
							if chip.Hovered() || close.Hovered() || close.FocusVisible() {
								// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Icon(assets.Icon("close")).Style(style.Width(12), style.Height(12), style.TextColor(p.Muted))
							} else if d := s.documents[tab.id]; tab.kind == "file" && d != nil && d.editor.Buffer.Modified() {
								// TODO(mygo 1.0): .Background(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(p.Muted))
							}
						})
					})
				}
			})
			// Keep the menu button outside the TabsBase focus group, while
			// including it in the same scrolling content as the chips.
			if len(s.tabs) > 0 {
				plus := tabStripButton("add-surface", "New surface", "New tab", "plus", 24, 13, p, reduceMotion)
				s.tabObserver.bind("plus", "", plus)
				plus.Menu(func(menu *ui.Menu) {
					if s.OnNewSideChat != nil && s.scopeID != "" {
						menu.Item(tr("Side chat")).Disabled(!s.canNewSideChat()).OnClick(func() {
							s.OpenSurface("sidechat")
						})
					}
					for _, item := range []struct{ kind, title string }{{"files", "Files"}, {"browser", "Browser"}, {"terminal", "Terminal"}, {"changes", "Changes"}, {"history", "History"}} {
						if (item.kind == "changes" || item.kind == "history") && !s.hasGit() {
							continue
						}
						menu.Item(tr(item.title)).OnClick(func() {
							if item.kind == "terminal" {
								s.NewTerminal()
							} else {
								s.OpenSurface(item.kind)
							}
						})
					}
				})
			}
			if move {
				s.moveTab(moveFrom, moveTo)
			}
			parts.List.OnChange(func() { s.selectTab(s.active) })
		})
		if s.OnToggleExpand != nil {
			icon, label := "expand-arrows", "Expand workspace"
			if expanded {
				icon, label = "collapse-arrows", "Collapse workspace"
			}
			expand := tabStripButton("expand-workspace", label, label, icon, 28, 16, p, reduceMotion).OnClick(s.OnToggleExpand)
			s.tabObserver.bind("expand", "", expand)
		}
	})
	s.renderTabTooltip(tips)
}

// Opaque strips use shell-color ramps; glass requires a subtree alpha mask.
func paintTabStripFades(painter *ui.Painter, r ui.Rect, background style.Color, left, right bool) {
	const band float32 = 36
	painter.Clip(r, 0, func() {
		if left {
			painter.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: band, H: r.H}, ui.LinearGradient{From: background, To: background.Alpha(0), Angle: 90}, 0)
		}
		if right {
			painter.FillGradient(ui.Rect{X: r.X + r.W - band, Y: r.Y, W: band, H: r.H}, ui.LinearGradient{From: background, To: background.Alpha(0), Angle: 270}, 0)
		}
	})
}

func tabStripButton(key, label, tooltip, icon string, size, glyphSize float32, p design.Tokens, reduceMotion bool) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(key)
	button := ui.ButtonBase().Label(tr(label)).Tooltip(tr(tooltip)).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(6), style.Align(style.Center), style.Justify(style.Center))
	alpha := float32(0)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if button.Hovered() {
		alpha = .11
	}
	// Button hover keeps its existing byte-color animation path.
	wash := style.RGBA(26, 26, 26, alpha)
	if p.Dark {
		wash = style.RGBA(235, 235, 235, alpha)
	}
	if reduceMotion {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(wash)
	} else {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): animations keyed on an element are gone: ui.AnimateColorTo(func() style.Color { … }, a) or ui.NewAnimatedColor, made once (see docs/ui/migration.md#animation)
		button.Background(button.AnimateColor("hover", wash, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.CubicBezier(.4, 0, .2, 1)}))
	}
	button.Children(func() {
		// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(assets.Icon(icon)).Style(style.Width(glyphSize), style.Height(glyphSize), style.TextColor(p.Muted))
	})
	return button
}

func tabIcon(kind string) string {
	switch kind {
	case "browser":
		return "globe"
	case "terminal", "background-task":
		return "terminal"
	case "background-tasks", "session-agents":
		return "list"
	case "session":
		return "chat-round-line"
	case "goal":
		return "checklist"
	case "history":
		return "git-branch"
	case "diff", "reply-diff", "changes":
		return "list"
	case "files":
		return "folder"
	default:
		return "plus"
	}
}

func (s *State) tabDetail(tab surface) string {
	if d := s.documents[tab.id]; tab.kind == "file" && d != nil {
		return d.file.Path
	}
	if b := s.browsers[tab.id]; tab.kind == "browser" && b != nil {
		return b.data.URL
	}
	return ""
}

func (s *State) moveTab(from, to tabDrag) {
	first, last := -1, -1
	for i, tab := range s.tabs {
		if tab.kind == from.Kind && tab.id == from.ID {
			first = i
		}
		if tab.kind == to.Kind && tab.id == to.ID {
			last = i
		}
	}
	if first < 0 || last < 0 || first == last {
		return
	}
	active := s.tabs[s.active]
	moved := s.tabs[first]
	if first < last {
		copy(s.tabs[first:last], s.tabs[first+1:last+1])
	} else {
		copy(s.tabs[last+1:first+1], s.tabs[last:first])
	}
	s.tabs[last] = moved
	for i, tab := range s.tabs {
		if tab == active {
			s.selectTab(i)
			break
		}
	}
}

func (s *State) closeOtherTabs(keep surface) {
	for i := len(s.tabs) - 1; i >= 0; i-- {
		if s.tabs[i] != keep {
			s.closeTab(i)
			if s.pendingClose.Peek() != "" {
				return
			}
		}
	}
}
