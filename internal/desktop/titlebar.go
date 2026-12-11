package desktop

import (
	"runtime"

	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	titlebarHeight     float32 = 38
	titlebarEdgeInset  float32 = 6
	titlebarControlGap float32 = 4
)

// HideNativeWindowButtons reports whether the app window hides its native
// caption controls so the title bar draws the shared SVG buttons. Windows
// draws them in the title bar; macOS keeps its traffic lights and Linux
// keeps the platform's controls. cmd/gcode passes it as
// mygo.WindowOptions.HideWindowButtons, so both sides agree on the layout.
const HideNativeWindowButtons = runtime.GOOS == "windows"

// titlebarWidths follows shell/tabs.rs panel_titlebar_widths. The caption
// clearance is paid once across the surface and Files columns; the two
// global toggles retain their own fixed slots outside the tabs' clip.
func titlebarWidths(right, files, available, caption float32) (surface, controls float32) {
	controls = max(files-caption, design.Controls().IconButtonSize*2+4)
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

// titlebarBandHeight is the band the title bar reserves at the top of the
// window. The chat route draws it as an overlay over the full-height pane
// surfaces, so the panes pad their own content down by the same value.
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

func (a *App) titlebar() { a.titlebarRow(false) }

// titlebarOverlay draws the title bar over the full-height content row: the
// panes reach the window's top edge (as the source's right pane does) and
// keep their content clear of this band.
func (a *App) titlebarOverlay() { a.titlebarRow(true) }

func (a *App) titlebarRow(overlay bool) {
	c := ui.Current()
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	bar := c.TitleBar()
	session := a.currentSession()
	onCanvas := a.route == "chat" && session.ID == ""
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	viewport, _ := c.Size()
	columns := a.frameColumns
	// A window that hides its native caption buttons leaves the right edge to
	// the title bar, which draws the same controls from the shared icons. A
	// full-screen window shows none of them, as the platform's own controls
	// disappear there, so the title bar reclaims the whole width.
	drawn := captionButtonsDrawn(a.captionButtons, a.win != nil && a.win.IsFullScreen(), bar.Right)
	caption := bar.Right + titlebarEdgeInset
	if drawn {
		caption = titlebarCaptionWidth() + titlebarControlGap + titlebarEdgeInset
	}
	height := titlebarLayoutHeight(bar)
	navigation, left := float32(0), float32(0)
	navigationWidth := titlebarNavigationLeft(bar) + design.Controls().IconButtonSize*2 + 5
	if !a.fit.Sidebar {
		navigation = navigationWidth
	} else if bar.Left > 0 {
		// While the sidebar moves, keep the title clear of the native buttons
		// and meet the collapsed navigation without a jump at the last frame.
		left = max(0, navigationWidth-columns.Sidebar)
	}
	takeover := a.route == "chat" && !onCanvas && a.workspaceTakeover()
	gapBudget := float32(24)
	if takeover {
		// In the source, row_left is sidebar-8 and the 8px row gap
		// cancels it. A collapsed sidebar instead clears the navigation.
		gapBudget = 0
		if !a.fit.Sidebar {
			gapBudget = 8
		}
	}
	surface, controls := titlebarWidths(columns.Right, columns.Files, viewport-columns.Sidebar-left-navigation-caption-gapBudget, caption)
	// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Key("main-titlebar").Style(s.Height(height), s.NoShrink(true), s.Width(s.Fill), s.Padding(0, caption, 0, left), s.Align(s.Center)).DragWindow()
	if overlay {
		// TODO(mygo 1.0): .Top is an attribute now: put s.Top(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Absolute is an attribute now: put s.Position(s.Absolute) in the element's Style, given a signal or a function of the state
		row.Absolute().Left(0).Right(0).Top(0)
	}
	row.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !a.fit.Sidebar {
			// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(titlebarTopPadding(bar)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Width(navigation), s.Height(height), s.NoShrink(true), s.Padding(titlebarTopPadding(bar), 0, 0, titlebarNavigationLeft(bar)), s.Gap(5), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				c.Key("titlebar-sidebar")
				iconButton("sidebar-minimalistic", tr("Toggle sidebar")).Role(ui.RoleToggleButton).
					Checked(false).Style(s.NoShrink(true)).OnClick(func() { a.setPanel(0, true) })
				c.Key("titlebar-back")
				iconButton("alt-arrow-left", tr("Back")).Style(s.NoShrink(true)).OnClick(func() { a.back(-1) })
			})
		}
		// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		identity := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(height), s.Align(s.Center))
		if !takeover {
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			identity.Padding(titlebarTopPadding(bar), 8, 0, 10).Gap(8)
		}
		identity.Children(func() {
			if a.route == "automations" {
				return
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.route == "settings" {
				ui.Text(tr(a.section)).Key("settings-title").Style(s.FontWeight(600), s.SingleLine(true))
				return
			}
			if takeover {
				return
			}
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(5), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if session.ID != "" {
					title := ui.Text(session.Title).Key("conversation-title").Style(s.FontWeight(600), s.SingleLine(true), s.MinWidth(0))
					// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
					ui.TooltipWhenTruncated(title, title, session.Title)
					name := a.deviceLabel()
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					device := ui.Text("~ @ "+name).Key("conversation-device").Style(s.TextColor(a.palette.Muted), s.SingleLine(true), s.MaxWidth(s.Percent(
						36)), s.NoShrink(true), s.MinWidth(0)).TruncateMiddle()
					ui.TooltipWhenTruncated(device, device, name)
				}
			})
			if session.ID != "" {
				c.Key("titlebar-session-info")
				_, infoVisible := a.infoVisibility()
				iconButton("info-circle", tr("Session information")).Role(ui.RoleToggleButton).
					Checked(infoVisible).Style(s.NoShrink(true)).OnClick(a.toggleInfo)
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.route == "chat" && !onCanvas {
			if a.fit.Right && surface >= 44 {
				// TODO(mygo 1.0): .Width(surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Width(surface), s.Height(height), s.NoShrink(true), s.Overflow(s.Clip)).Children(func() { a.workspace.TabStrip(a.rightExpanded) })
			}
			// TODO(mygo 1.0): .Width(controls) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(titlebarTopPadding(bar)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Width(controls), s.Height(height), s.NoShrink(true), s.Padding(titlebarTopPadding(bar), 0, 0, 0), s.Gap(4), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				c.Key("titlebar-files")
				iconButton("folder-tree", tr("Files")).Role(ui.RoleToggleButton).
					Checked(a.fit.Files).Style(s.NoShrink(true)).OnClick(func() { a.togglePanel(2) })
				c.Key("titlebar-right-pane")
				iconButton("split-columns", tr("Toggle right pane")).Role(ui.RoleToggleButton).
					Checked(a.fit.Right).Style(s.NoShrink(true)).OnClick(func() { a.togglePanel(1) }).ContextMenu(func(m *ui.Menu) {
					m.Item(tr("Expand pane")).Checked(a.rightExpanded).OnClick(func() {
						a.toggleWorkspaceExpanded()
					})
					m.Item(tr("Terminal panel")).Checked(a.terminal).OnClick(func() {
						a.toggleTerminal()
					})
				})
			})
		}
		if drawn {
			a.captionControls(height)
		}
	})
}

// captionControls draws the window's caption buttons where the platform's
// own are hidden. Each button keeps the title bar's shared 28px target, 16px
// glyph, 4px rhythm and 4px top padding, so the cluster sits on the same
// center line as the Files and pane toggles beside it.
func (a *App) captionControls(height float32) {
	c := ui.Current()
	maximized := a.win != nil && a.win.IsMaximized()
	maximizeIcon, maximizeLabel := captionMaximizeGlyph(maximized), tr("Maximize window")
	if maximized {
		maximizeLabel = tr("Restore window")
	}
	ui.Row().Key("window-caption-controls").Style(s.Position(s.Absolute), s.Top(0), s.Right(titlebarEdgeInset), s.Height(height), s.Padding(4, 0, 0, 0), s.Gap(titlebarControlGap), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		c.Key("window-minimize")
		iconButton("caption-minimize", tr("Minimize window")).Style(s.NoShrink(true)).OnClick(func() {
			if a.win != nil {
				a.win.Minimize()
			}
		})
		c.Key("window-maximize")
		iconButton(maximizeIcon, maximizeLabel).Style(s.NoShrink(true)).MaximizeButton().OnClick(func() {
			if a.win == nil {
				return
			}
			if a.win.IsMaximized() {
				a.win.Unmaximize()
				return
			}
			a.win.Maximize()
		})
		c.Key("window-close")
		windowCloseButton(tr("Close window")).Style(s.NoShrink(true)).OnClick(func() {
			if a.win != nil {
				a.win.Close()
			}
		})
	})
}
