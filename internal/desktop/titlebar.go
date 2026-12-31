package desktop

import (
	"runtime"

	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	titlebarHeight     float32 = design.WorkspacePaneHeaderHeight
	titlebarEdgeInset  float32 = 6
	titlebarControlGap float32 = 4
)

// HideNativeWindowButtons reports whether the app window hides its native
// caption controls so the title bar draws the shared SVG buttons. Windows
// draws them in the title bar; macOS keeps its traffic lights and Linux
// keeps the platform's controls. cmd/gcode passes it as
// mygo.WindowOptions.HideWindowButtons, so both sides agree on the layout.
const HideNativeWindowButtons = runtime.GOOS == "windows"

// The tab strip spans both tool columns, up to the window actions.
// With just the file dock open, keep session information above its own card.
func titlebarWidths(right, files, available, caption float32) (surface, controls float32) {
	controls = design.Controls().IconButtonSize*2 + titlebarControlGap
	if right == 0 {
		controls = max(controls, files-caption)
	}
	surface = max(0, min(right+files-caption-controls, available-controls))
	return surface, controls
}

// titlebarCaptionWidth is the room the window's own caption buttons take:
// three 28px controls and the two gaps between them.
func titlebarCaptionWidth() float32 {
	return design.Controls().IconButtonSize*3 + titlebarControlGap*2
}

// captionButtonsDrawn reports whether the title bar draws the window's
// caption controls: only where the window hides the platform's own, never in
// full screen where the platform hides its controls too, and never over a
// caption area the platform still reports.
func captionButtonsDrawn(hidesNative, fullscreen bool, nativeRight float32) bool {
	return hidesNative && !fullscreen && nativeRight == 0
}

func titlebarBandHeight() float32 {
	return max(titlebarHeight, design.Controls().IconButtonSize+8)
}

// captionMaximizeGlyph swaps the maximize glyph for the restore glyph while
// the window is maximized, as the platform's own caption button does.
func captionMaximizeGlyph(maximized bool) string {
	if maximized {
		return "caption-restore"
	}
	return "caption-maximize"
}

// Native macOS controls report their occupied band; center our controls in it.
func titlebarLayoutHeight(bar ui.TitleBar) float32 {
	return max(titlebarBandHeight(), bar.Height)
}

func titlebarTopPadding(bar ui.TitleBar) float32 {
	if bar.Left > 0 {
		return 0
	}
	return 4
}

func titlebarNavigationLeft(bar ui.TitleBar) float32 {
	if bar.Left > 0 {
		return bar.Left + 12
	}
	return 10
}

type captionWindowState struct {
	maximized, fullscreen bool
}

// Split headers must leave the navigation, session info, tool tabs and
// platform caption targets unobstructed, even while a column is resizing.
func (a *App) paneHeaderInsets(bar ui.TitleBar, rect worklayout.Rect) (float32, float32) {
	if rect.Y > float64(a.shellBand) {
		return 0, 0
	}
	start := titlebarNavigationLeft(bar) + design.Controls().IconButtonSize*2 + 5
	end := bar.Right + titlebarEdgeInset
	if captionButtonsDrawn(a.captionButtons, a.captionState.Get().fullscreen, bar.Right) {
		end += titlebarCaptionWidth() + titlebarControlGap
	}
	w := a.trackedWidths()
	end = max(end+design.Controls().IconButtonSize*2+4, w.Right+w.Files+design.WorkspaceInset)
	end += design.Controls().IconButtonSize + 8
	return max(0, start-float32(rect.X)), max(0, float32(rect.Right())-(a.shellWidth-end))
}

func (a *App) titlebar() {
	c := ui.Current()
	bar := c.TitleBar()
	if a.captionState == nil {
		a.captionState = ui.NewSignal(captionWindowState{})
	}
	viewport := c.Size()
	session := a.currentSession()
	onCanvas := a.route == "chat" && session.ID == ""
	takeover := a.route == "chat" && !onCanvas && a.workspaceTakeover()
	drawn := func() bool {
		return captionButtonsDrawn(a.captionButtons, a.captionState.Get().fullscreen, bar.Get().Right)
	}
	height := func() float32 { return titlebarLayoutHeight(bar.Get()) }
	navigationWidth := func() float32 {
		return titlebarNavigationLeft(bar.Get()) + design.Controls().IconButtonSize*2 + 5
	}
	left := func() float32 {
		if a.fit.Sidebar && bar.Get().Left > 0 {
			return max(0, navigationWidth()-a.trackedWidths().Sidebar)
		}
		return 0
	}
	caption := func() float32 {
		if drawn() {
			return titlebarCaptionWidth() + titlebarControlGap + titlebarEdgeInset
		}
		return bar.Get().Right + titlebarEdgeInset
	}
	widths := func() (float32, float32) {
		columns := a.trackedWidths()
		navigation := float32(0)
		gapBudget := float32(24)
		if !a.fit.Sidebar {
			navigation = navigationWidth()
		}
		if takeover {
			gapBudget = 0
			if !a.fit.Sidebar {
				gapBudget = 8
			}
		}
		reserved := caption()
		return titlebarWidths(columns.Right, columns.Files+design.WorkspaceInset,
			viewport.Get().Width-columns.Sidebar-left()-navigation-reserved-gapBudget, reserved)
	}
	surface := func() float32 { width, _ := widths(); return width }
	controls := func() float32 { _, width := widths(); return width }
	top := func() float32 { return titlebarTopPadding(bar.Get()) }
	ui.Row().Key("main-titlebar").Style(s.Height(height), s.NoShrink(true), s.Width(s.Fill),
		s.Dynamic(func() s.Attr { return s.Padding(0, caption(), 0, left()) }), s.Align(s.Center)).DragWindow().Children(func() {
		if !a.fit.Sidebar {
			ui.Row().Style(s.Width(navigationWidth), s.Height(height), s.NoShrink(true), s.Dynamic(func() s.Attr { return s.Padding(top(), 0, 0, titlebarNavigationLeft(bar.Get())) }), s.Gap(5), s.Align(s.Center)).Children(func() {
				a.sidebarToggle(false).Style(s.NoShrink(true))
				iconButton("alt-arrow-left", tr("Back")).Key("titlebar-back").Style(s.NoShrink(true)).OnClick(func() { a.back(-1) })
			})
		}
		identity := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(height), s.Align(s.Center))
		if !takeover {
			identity.Style(s.Dynamic(func() s.Attr { return s.Padding(top(), 8, 0, 10) }), s.Gap(8))
		}
		identity.Children(func() {
			if a.route == "automations" || a.route == "boards" || a.route == "legion" {
				return
			}
			if a.route == "settings" {
				ui.Text(tr("Settings")).Key("settings-title").Style(s.FontWeight(600), s.SingleLine(true))
				return
			}
			if takeover {
				return
			}
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(5), s.Align(s.Center)).Children(func() {
				if session.ID == "" {
					return
				}
				ui.Show(func() bool {
					a.paneRevision().Get()
					a.shellRevisionSignal().Get()
					return !a.splitPanesVisible()
				}, func() {
					ui.DynamicOn(a.activeSessionSignal().Get, func(id string) {
						edit := newConversationTitleEdit()
						a.editableConversationTitle(id, edit, func(restore bool) {
							text := func() string {
								a.transcriptUpdates().Get()
								return a.currentSession().Title
							}
							ui.Row().Style(s.MinWidth(0), s.Shrink(1)).Children(func() {
								ui.Text(text).Key("conversation-title").Style(conversationTitleStyle()).TooltipTruncated()
								title := ui.Box().Key("conversation-title-button").Role(ui.RoleButton).Focusable().
									Label(func() string { return tr("Rename session") + " " + text() }).
									Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Cursor(s.CursorPointer))
								if restore {
									title.AutoFocus()
								}
								x := float32(-1)
								title.OnPointer(func(ev ui.PointerEvent) {
									if ev.Kind == ui.PointerPress {
										x = ev.X
									}
								}).OnClick(func() { edit.start(x) })
							})
						})
					})
					ui.Text("~ @ "+a.deviceLabel()).Key("conversation-device").Style(s.TextColor(a.palette.Muted), s.SingleLine(true), s.MaxWidth(s.Percent(36)), s.NoShrink(true), s.MinWidth(0)).TruncateMiddle().TooltipTruncated()
				})
			})
			if session.ID != "" {
				iconButton("info-circle", tr("Session information")).Key("titlebar-session-info").Role(ui.RoleToggleButton).
					Checked(a.sessionInfoVisible).Style(s.NoShrink(true)).OnClick(a.toggleInfo)
			}
		})
		if a.route == "chat" && !onCanvas {
			ui.Show(func() bool { return a.fit.Right && surface() >= 44 }, func() {
				ui.Box().Style(s.Width(surface), s.Height(height), s.NoShrink(true), s.Justify(s.Center), s.Overflow(s.Clip)).Children(func() { a.workspace.TabStrip(a.workspaceExpansion().Get) })
			})
			ui.Row().Style(s.Width(controls), s.Height(height), s.NoShrink(true), s.Dynamic(func() s.Attr { return s.Padding(top(), 0, 0, 0) }), s.Gap(4), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				iconButton("folder-tree", tr("Files")).Key("titlebar-files").Role(ui.RoleToggleButton).
					Checked(a.fit.Files).Style(s.NoShrink(true)).OnClick(func() { a.togglePanel(2) })
				iconButton("split-columns", tr("Toggle right pane")).Key("titlebar-right-pane").Role(ui.RoleToggleButton).
					Checked(a.fit.Right).Style(s.NoShrink(true)).OnClick(func() { a.togglePanel(1) }).ContextMenu(func(m *ui.Menu) {
					designsystem.Menu(m)
					m.Item(tr("Expand pane")).Checked(a.rightExpanded).OnClick(func() {
						a.toggleWorkspaceExpanded()
					})
					m.Item(tr("Terminal")).OnClick(func() {
						a.toggleTerminal()
					})
				})
			})
		}
		ui.Show(drawn, func() { a.captionControls(height) })
	})
}

func (a *App) sidebarToggle(open bool) ui.Element {
	key := "titlebar-sidebar"
	if open {
		key = "sidebar-toggle"
	}
	button := iconButton("sidebar-minimalistic", tr("Toggle sidebar")).Key(key).Role(ui.RoleToggleButton).
		Checked(open).OnClick(func() {
		a.sidebarToggleFocus = true
		a.setPanel(0, !open)
	})
	// The control moves between two different title bars. MyGo preserves
	// focus on rebuilds within one path, so explicitly hand it across paths.
	if a.sidebarToggleFocus {
		button.AutoFocus(ui.FocusOptions{PreventScroll: true})
		if !a.panelAnimating(0) {
			a.sidebarToggleFocus = false
		}
	}
	return button
}

// captionControls draws the window's caption buttons where the platform's
// own are hidden. Each button keeps the title bar's shared 28px target, 16px
// glyph, 4px rhythm and 4px top padding, so the cluster sits on the same
// center line as the Files and pane toggles beside it.
func (a *App) captionControls(height func() float32) {
	label := func() string {
		if a.captionState.Get().maximized {
			return tr("Restore window")
		}
		return tr("Maximize window")
	}
	ui.Row().Key("window-caption-controls").Style(s.Position(s.Absolute), s.Top(0), s.Right(titlebarEdgeInset), s.Height(height), s.Padding(4, 0, 0, 0), s.Gap(titlebarControlGap), s.Align(s.Center)).Children(func() {
		iconButton("caption-minimize", tr("Minimize window")).Key("window-minimize").Style(s.NoShrink(true)).OnClick(func() {
			if a.win != nil {
				a.win.Minimize()
			}
		})
		controlIconButton("").Key("window-maximize").Label(label).Tooltip(label).
			Style(s.NoShrink(true)).MaximizeButton().Children(func() {
			ui.Dynamic(func() {
				icon(captionMaximizeGlyph(a.captionState.Get().maximized), design.Controls().IconSize)
			})
		}).OnClick(func() {
			if a.win == nil {
				return
			}
			if a.win.IsMaximized() {
				a.win.Unmaximize()
				return
			}
			a.win.Maximize()
		})
		windowCloseButton(tr("Close window")).Key("window-close").Style(s.NoShrink(true)).OnClick(func() {
			if a.win != nil {
				a.win.Close()
			}
		})
	})
}
