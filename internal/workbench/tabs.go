package workbench

import (
	"math"
	"strings"
	"time"

	"gcode/internal/assets"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TabDrag is one workspace tab dragged by its chip (docs/workspace-split.md
// section 7): the tab strip reorders tabs with it, and a desktop leaf target
// reads the same payload to pull the surface out into its own leaf. Title is
// what a pane header names the new leaf after.
type TabDrag struct {
	Kind, ID, Title string
	// Host is the workspace state the dragged chip belongs to: "" is the
	// right-column workspace, a leaf carries its pane ID.
	Host string
	// source is the state that owns the dragged chip, so a chip another
	// state's tab passes over never reorders the wrong tab list.
	source *State
}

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
	s.systemDark = ui.Untrack(c.Theme).Dark
	for _, terminal := range s.terminals {
		s.configureTerminal(terminal)
	}
}

// reduceMotion is the workspace's copy of the app's shared motion guard: an
// appearance setting that asks for less motion, a window paused in the
// background, or an explicit preference, and otherwise the desktop's own
// setting. The workspace reads the settings it is given rather than importing
// the desktop package.
func (s *State) reduceMotion(systemReduced bool) bool {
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
		return systemReduced
	}
}

// TabStrip uses the official TabsBase focus and keyboard model inside a native
// horizontal scroller. File chips grow to fit their title up to a width limit.
func (s *State) TabStrip(expanded func() bool) {
	c := ui.Current()
	ui.OnCleanup(s.tabTooltip.reset)
	type stripState struct {
		revision uint64
		reduced  bool
		font     string
		fontSize float32
	}
	ui.DynamicOn(func() stripState {
		theme := c.Theme()
		return stripState{s.tabUpdates().Get(), s.reduceMotion(c.Preferences().ReduceMotion), theme.Font, theme.FontSize}
	}, func(state stripState) { s.tabStrip(expanded, state.reduced) })
}

func (s *State) tabStrip(expanded func() bool, reduceMotion bool) {
	// Consume only the request this pass can render. A synchronous menu
	// choice below may select a new tab after the chips were already built;
	// that request belongs to the next build pass.
	c := ui.Current()
	reveal := s.revealTab
	s.revealTab = false
	s.syncAppearance()
	p := s.palette()
	fontSize := design.TextSize(design.TextBase)
	titleTypography := style.Of(style.Font(ui.Untrack(c.Theme).Font), style.FontSize(fontSize), style.FontFeatures(design.ReferenceFontFeatures()))
	s.tabTooltip.reconcile(s.viewKey("tab-tooltip:"), len(s.tabs))
	ui.Watch(func() bool { return len(c.KeysDown()) != 0 }, func(held, _ bool) {
		if held {
			s.tabTooltip.dismissVisible(nil)
		}
	})
	// shell/tabs.rs supplies one 4px top inset over the transparent titlebar;
	// its fixed expand button follows the scrolling chips and add-tab button.
	row := ui.Row().Key(s.viewKey("workspace-tabs:")).Label(tr("Workspace tabs")).ObserveInput(s.tabTooltip.input)
	row.OnShortcut(ui.Cmd|ui.Shift, ui.KeyT, func() { s.ReopenClosedBrowser() })
	row.OnScroll(func(event ui.ScrollEvent) bool {
		bounds := row.Bounds()
		point := ui.Point{X: bounds.X + event.X, Y: bounds.Y + event.Y}
		owner := s.tabTooltip.visible()
		if owner != nil && !owner.card.Contains(point) {
			owner = nil
		}
		s.tabTooltip.dismissVisible(owner)
		return false
	})
	row.Style(style.Width(style.Fill), style.Height(38), style.NoShrink(true), style.Gap(4), style.Padding(4, 4, 0, 8), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
		viewport := ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill))
		scroll, vibrancy := s.tabScroll, c.Vibrancy()
		fade := func() [2]bool {
			if design.Glass(p, s.snapshot.Settings.Appearance.Surface, vibrancy.Get()).A != 255 {
				return [2]bool{}
			}
			x, maximum := scroll.X(), scroll.MaxX()
			return [2]bool{x > 1, x < maximum-1}
		}
		viewport.DrawOver(func(painter *ui.Painter, r ui.Rect) {
			edges := ui.Untrack(fade)
			paintTabStripFades(painter, r, p.Shell, edges[0], edges[1])
		})
		ui.Watch(fade, func(_, _ [2]bool) { viewport.Repaint() })
		viewport.Children(func() {
			scroller := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill), style.Height(style.Fill), style.Gap(4), style.Align(style.Center)).Label(tr("Scroll workspace tabs")).TrackScroll(scroll).Scrollbars(false)
			scroller.Children(func() {
				var activeChip ui.Element
				parts := ui.TabsBase(s.tabSelection)
				parts.List.Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					for i, tab := range s.tabs {
						title := s.tabTitle(tab)
						textWidth := c.ShapeText(title, titleTypography, 0).Width
						const chromeWidth = 2*tabPadding + 2*tabGap + tabIconSlot + tabCloseSlot
						width := min(maxTabWidth, max(minTabWidth, float32(math.Ceil(float64(textWidth)))+chromeWidth))
						// Keep close beside the semantic tab: MyGo treats tabs as
						// accessibility leaves and would hide a nested button.
						slot := ui.Box().Key("workspace-tab-slot:"+tab.kind+":"+tab.id).Style(style.Width(width), style.Height(24), style.NoShrink(true))
						slot.Children(func() {
							designsystem.TabMark(s.tabSelection, i, func(painter *ui.Painter, r ui.Rect) {
								paintTabChipWash(painter, r, p.Dark, true)
							})
							pinned := s.pinnedTab(tab)
							detail := func() string { return s.tabDetail(tab) }
							chip := parts.Tab().Key(tab.kind+":"+tab.id).Label(title).Description(detail).Style(style.Width(width), style.Height(24), style.Padding(0, tabPadding), style.Gap(tabGap), style.Radius(6)).Drag(TabDrag{Kind: tab.kind, ID: tab.id, Title: title, Host: s.Host, source: s}).DragLook(designsystem.DragLift()).OnDragging(s.tabDragHeld)
							tooltipDetail := func() string {
								text := detail()
								if text == title && textWidth <= width-chromeWidth {
									return ""
								}
								return text
							}
							hover := ui.NewSignal(false)
							selected := func() bool { return i == s.tabSelection.Get() }
							armTabTooltip := s.tabTooltip.observe(i, false, tooltipDetail, chip, slot, func(in bool) { hover.Set(in); chip.Repaint() }, nil)

							chip.Draw(func(painter *ui.Painter, r ui.Rect) {
								if hover.Peek() && s.tabSelection.Peek() != i {
									paintTabChipWash(painter, r, p.Dark, false)
								}
							})
							firstSelection := true
							ui.Watch(selected, func(on, _ bool) {
								chip.Repaint()
								if on {
									activeChip = chip
									if !firstSelection || reveal {
										chip.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
									}
								}
								firstSelection = false
							})
							chip.OnDrop(func(dragged TabDrag, at ui.Point) {
								if dragged.source != s {
									// A tab from another workspace never reorders this one:
									// the host passes it to the leaf under the pointer (section 7).
									if s.OnForeignTabDrop != nil {
										s.OnForeignTabDrop(dragged, at)
									}
									return
								}
								s.moveTab(dragged, TabDrag{Kind: tab.kind, ID: tab.id})
							})
							chip.ContextMenu(func(menu *ui.Menu) {
								designsystem.Menu(menu)
								others := len(s.tabs) - s.pinCount()
								if !pinned {
									others--
								}
								if tab.kind == "browser" && (pinned || s.canRememberBrowser(s.browsers[tab.id])) {
									label := "Pin tab"
									if pinned {
										label = "Unpin tab"
									}
									menu.Item(tr(label)).Disabled(!pinned && s.pinCount() >= maxBrowserPins).OnClick(func() {
										s.setBrowserPinned(tab.id, !pinned)
									})
								}
								menu.Item(tr("Close tab")).Disabled(pinned).OnClick(func() {
									s.closeTab(s.tabIndex(tab.kind, tab.id))
								})
								menu.Item(tr("Close other tabs")).Disabled(others <= 0).OnClick(func() {
									s.closeOtherTabs(tab)
								})
								s.reopenBrowserMenu(menu)
							})
							chip.Children(func() {
								ui.Box().Style(style.Width(tabIconSlot), style.Height(tabIconSlot), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
									if tab.kind == "file" && s.documents[tab.id] != nil {
										icon := ui.Image(sourceFileIcon(s.documents[tab.id].file, false, p.Dark)).Style(style.Width(14), style.Height(14))
										icon.Style(ui.LiveOpacity(func() float32 {
											if selected() {
												return 1
											}
											return .78
										}))
									} else {
										icon := ui.Icon(assets.Icon(tabIcon(tab.kind))).Style(style.Width(12), style.Height(12), style.TextColor(p.Muted))
										icon.Style(ui.LiveOpacity(func() float32 {
											if selected() {
												return 1
											}
											return .7
										}))
									}
								})
								ui.Text(title).Style(titleTypography, style.SingleLine(true), style.Grow(1), style.MinWidth(0),
									style.TextColor(func() style.Color {
										if selected() {
											return p.Text
										}
										return p.Muted
									})).TruncateMiddle()
								ui.Box().Style(style.Width(tabCloseSlot), style.NoShrink(true), style.Align(style.Center)).Children(func() {
									if pinned {
										ui.Icon(assets.Icon("pin")).Style(style.Width(12), style.Height(12), style.TextColor(p.Muted))
									}
								})
							})
							if pinned {
								chip.Description(tr("Pinned tab") + " " + detail())
								return
							}
							close := ui.ButtonBase().Key("workspace-close:"+tab.kind+":"+tab.id).Label(tr("Close tab ")+title).Description(tr("Close tab")).Style(style.Position(style.Absolute), style.Right(tabPadding), style.Top(3), style.Width(tabCloseSlot), style.Height(tabCloseSlot), style.Radius(4)).OnClick(func() { s.closeTab(i) })
							closeHover := ui.NewSignal(false)
							closeFocus := ui.NewSignal(false)
							close.OnFocus(func(in bool) {
								closeFocus.Set(in && close.FocusVisible())
							})
							s.tabTooltip.observe(i, true, func() string { return tr("Close tab") }, close, close, func(in bool) { closeHover.Set(in) }, armTabTooltip)
							close.Children(func() {
								ui.Show(func() bool { return hover.Get() || closeHover.Get() || closeFocus.Get() }, func() {
									ui.Icon(assets.Icon("close")).Style(style.Width(12), style.Height(12), style.TextColor(p.Muted))
								}, func() {
									if d := s.documents[tab.id]; tab.kind == "file" && d != nil && d.editor.Buffer.Modified() {
										ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(p.Muted))
									}
								})
							})
						})
					}
				})
				// Keep the menu button outside the TabsBase focus group, while
				// including it in the same scrolling content as the chips.
				if len(s.tabs) > 0 {
					plus := tabStripButton("add-surface", "New surface", "New tab", "plus", 24, 13, p, reduceMotion)
					plus.Menu(func(menu *ui.Menu) {
						designsystem.Menu(menu)
						s.reopenBrowserMenu(menu)
						if s.OnNewSideChat != nil && s.scopeID != "" {
							menu.Item(tr("Side chat")).Disabled(!s.canNewSideChat()).OnClick(func() {
								s.OpenSurface("sidechat")
							})
						}
						for _, item := range []struct{ kind, title string }{{"files", "Files"}, {"browser", "Browser"}, {"host-browser", "Remote browser"}, {"terminal", "Terminal"}, {"requests", "Requests"}, {"changes", "Changes"}, {"history", "History"}} {
							if item.kind == "requests" && (s.RenderRequests == nil || s.scopeID == "") {
								continue
							}
							if item.kind == "host-browser" && !s.CanViewHostBrowser(s.scopeID) {
								continue
							}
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
				parts.List.OnChange(func() { s.selectTab(s.tabSelection.Peek()) })
				// A shell resize can remount the strip. Preserve the last measured
				// width across mounts, leaving manual scrolling alone at equal width.
				size := scroller.Size()
				ui.Watch(func() float32 { return size.Get().Width }, func(width, _ float32) {
					if width <= 0 {
						return
					}
					if width < s.tabViewportWidth {
						activeChip.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
					}
					s.tabViewportWidth = width
				})
			})
		})
		if s.OnToggleExpand != nil {
			ui.DynamicOn(func() bool { return expanded != nil && expanded() }, func(open bool) {
				icon, label := "expand-arrows", "Expand workspace"
				if open {
					icon, label = "collapse-arrows", "Collapse workspace"
				}
				tabStripButton("expand-workspace", label, label, icon, 28, 16, p, reduceMotion).OnClick(s.OnToggleExpand)
			})
		}
	})
	ui.DynamicOn(s.tabTooltip.revision.Get, func(_ uint64) { s.renderTabTooltip(tabTooltipPass{visible: s.tabTooltip.visible()}) })
}

func (s *State) reopenBrowserMenu(menu *ui.Menu) {
	if len(s.closedBrowsers) != 0 {
		menu.Item(tr("Reopen closed tab")).Shortcut(ui.Cmd|ui.Shift, ui.KeyT).OnClick(func() { s.ReopenClosedBrowser() })
	}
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
	button := ui.ButtonBase().Key(key).Label(tr(label)).Tooltip(tr(tooltip)).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(6), style.Align(style.Center), style.Justify(style.Center))
	hover := ui.NewSignal(false)
	button.OnHover(func(in bool) { hover.Set(in) })
	wash := func() style.Color {
		alpha := float32(0)
		if hover.Get() {
			alpha = .11
		}
		if p.Dark {
			return style.RGBA(235, 235, 235, alpha)
		}
		return style.RGBA(26, 26, 26, alpha)
	}
	if reduceMotion {
		button.Style(style.Background(wash))
	} else {
		animated := ui.AnimateColorTo(wash, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.CubicBezier(.4, 0, .2, 1)})
		button.Style(style.Background(animated.Get))
	}
	button.Children(func() {
		ui.Icon(assets.Icon(icon)).Style(style.Width(glyphSize), style.Height(glyphSize), style.TextColor(p.Muted))
	})
	return button
}

func tabIcon(kind string) string {
	switch kind {
	case "browser":
		return "globe"
	case "host-browser":
		return "monitor"
	case "terminal", "background-task":
		return "terminal"
	case "background-tasks", "session-agents":
		return "list"
	case "session":
		return "chat-round-line"
	case "requests":
		return "metrics-database"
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
	if tab.kind == "requests" {
		if i := s.snapshot.SessionIndex(tab.id); i >= 0 {
			return s.snapshot.Sessions[i].Title
		}
	}
	if d := s.documents[tab.id]; tab.kind == "file" && d != nil {
		return d.file.Path
	}
	if b := s.browsers[tab.id]; tab.kind == "browser" && b != nil {
		return b.data.URL
	}
	return ""
}

func (s *State) moveTab(from, to TabDrag) {
	first, last := -1, -1
	for i, tab := range s.tabs {
		if tab.kind == from.Kind && tab.id == from.ID {
			first = i
		}
		if tab.kind == to.Kind && tab.id == to.ID {
			last = i
		}
	}
	if first < 0 || last < 0 || first == last || s.pinnedTab(s.tabs[first]) != s.pinnedTab(s.tabs[last]) {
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
			s.quietTabs(func() { s.selectTab(i) })
			break
		}
	}
	s.refreshTabs()
}

func (s *State) closeOtherTabs(keep surface) {
	for i := len(s.tabs) - 1; i >= 0; i-- {
		if tab := s.tabs[i]; tab.kind != keep.kind || tab.id != keep.id {
			s.closeTab(i)
			if s.pendingClose.Peek() != "" {
				return
			}
		}
	}
}
