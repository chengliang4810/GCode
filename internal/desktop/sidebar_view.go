package desktop

import (
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"time"
)

func (a *App) sidebarView() {
	// The sidebar's tone: the reference's sidebar_tone, a wash over the
	// shell glass with a hairline on its right edge, painted under the
	// sidebar's own content (crates/ui/src/shell.rs).
	c := ui.Current()
	tone := design.SidebarTone(a.palette)
	// TODO(mygo 1.0): .Background(tone) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Label(tr("Session sidebar")).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(tone)).Draw(func(p *ui.Painter, bounds ui.Rect) {
		p.Fill(ui.Rect{X: bounds.X + bounds.W - 1, Y: bounds.Y, W: 1, H: bounds.H}, a.palette.Border, 0)
	}).Children(func() {
		// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
		bar := c.TitleBar()
		// TODO(mygo 1.0): .Height(titlebarLayoutHeight(bar)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(titlebarTopPadding(bar)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key("sidebar-titlebar").Style(style.Dynamic(func() style.Attr {
			title := bar.Get()
			return style.Of(style.Height(titlebarLayoutHeight(title)), style.Padding(titlebarTopPadding(title), 8, 0, titlebarNavigationLeft(title)))
		}), style.Gap(4), style.Align(style.Center)).DragWindow().Children(func() {
			a.sidebarToggle(true)
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("alt-arrow-left", tr("Back")).Disabled(a.historyIndex <= 0).OnClick(func() { a.back(-1) })
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("alt-arrow-right", tr("Forward")).Disabled(a.historyIndex+1 >= len(a.history)).OnClick(func() { a.back(1) })
			ui.Spacer()
			ui.Show(func() bool { return a.routeSignal().Get() == "settings" }, func() {
				iconButton("plus", tr("New conversation")).OnClick(a.newConversation)
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		ui.DynamicOn(func() bool { return a.routeSignal().Get() == "settings" }, func(settings bool) {
			if settings {
				a.settingsNavigation()
			} else {

				a.sidebarNavigation()
				a.sidebarListToolbar()
				rows := a.sidebarRows()
				reveal := a.prepareSidebarList(rows)
				items := ui.NewSignalFunc(rows, nil)
				selectedKey := ""
				if i := a.sidebarUI.selection; i >= 0 && i < len(rows) {
					selectedKey = rows[i].Key
				}
				key := ui.NewSignal(selectedKey)
				list := ui.List(items, func(row sidebarRow) string { return row.Key }, func(row sidebarRow, native ui.ListRow) {
					i := native.Index()
					if row.Inset {
						// Indent the nested row by shrinking its box, not by
						// shifting it: a margin moves a full-width row past the
						// list's right padding, so its wash ran to the sidebar's
						// edge while top-level rows stopped short.
						// TODO(mygo 1.0): .Padding(design.Sidebar().ChildInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Column().Style(style.Width(style.Fill), style.Padding(0, 0, 0, design.Sidebar().ChildInset)).Children(func() {
							a.sidebarConversationContent(row)
						})
					} else if row.Project {
						ui.DynamicOn(func() bool {
							a.sidebarUI.updates().Get()
							return a.expanded[row.Group]
						}, func(bool) { a.sidebarProjectRow(row) })
					} else if row.Key == "section:projects" || row.Key == "section:conversations" || row.Key == "section:grouped" {
						ui.DynamicOn(func() bool {
							a.sidebarUI.updates().Get()
							if row.Key == "section:projects" {
								return a.sidebarUI.projectsClosed
							}
							return a.sidebarUI.conversationsClosed
						}, func(bool) { a.sidebarSection(row) })
					} else if row.Header != "" {
						ui.DynamicOn(func() struct {
							closed, editing bool
							failure         string
						} {
							a.sidebarUI.updates().Get()
							editing := row.SessionGroup && a.sidebarUI.renameID == "group:"+row.GroupID
							failure := ""
							if editing {
								failure = a.sidebarUI.renameError
							}
							return struct {
								closed, editing bool
								failure         string
							}{a.expanded[row.Key], editing, failure}
						}, func(_ struct {
							closed, editing bool
							failure         string
						}) {
							a.sidebarHeader(row, i)
						})
					} else {
						a.sidebarConversationContent(row)
					}
				}).Label(tr("Sessions list")).Style(style.Grow(1), style.Width(style.Fill),
					style.Dynamic(func() style.Attr { return style.Padding(4, design.Sidebar().PaddingX, 4, sidebarLeftInset(bar.Get())) }), style.Gap(design.Sidebar().RowGap))
				list.Select(key).MenuKeepsSelection().SelectionColor(style.Transparent).SelectionTextColor(a.palette.Text)
				list.RowStyle(style.Hover(style.Background(style.Transparent)))
				list.RowLabel(func(row sidebarRow) string {
					if row.Empty {
						return a.sidebarEmptyText(row)
					}
					if row.Header != "" {
						return a.sidebarHeaderText(row)
					}
					return row.Session.Title
				}).Reorder(func(from []int, to int) { a.reorderSidebarRows(items.Peek(), from, to) })
				selectRow := func(id string) bool {
					for i, row := range items.Peek() {
						if row.Key == id && row.Session.ID != "" && row.Header == "" && !row.More && !row.Empty {
							a.sidebarUI.selection = i
							return true
						}
					}
					return false
				}
				list.OnChange(func() {
					if selectRow(key.Peek()) {
						a.openSidebarSelection(items.Peek())
					}
				})
				list.OnActivate(func(row sidebarRow) {
					if selectRow(row.Key) {
						a.openSidebarSelection(items.Peek())
					}
				})
				list.OnKey(func(event ui.KeyEvent) bool {
					if event.Mods != 0 || !list.Focused() {
						return false
					}
					rows := items.Peek()
					i, step := a.sidebarUI.selection, 1
					switch event.Key {
					case ui.KeyUp:
						step = -1
						if i < 0 {
							i = len(rows)
						}
					case ui.KeyDown:
					case ui.KeyHome:
						i = -1
					case ui.KeyEnd:
						i, step = len(rows), -1
					default:
						return false
					}
					for i += step; i >= 0 && i < len(rows); i += step {
						if selectRow(rows[i].Key) {
							key.Set(rows[i].Key)
							list.ScrollTo(i, 0)
							a.openSidebarSelection(items.Peek())
							break
						}
					}
					return true
				})
				if reveal >= 0 {
					list.ScrollTo(reveal, 0)
				}
				ui.Watch(a.sidebarUI.updates().Get, func(revision, previous uint64) {
					if revision == previous {
						return
					}
					rows := a.sidebarRows()
					reveal := a.prepareSidebarList(rows)
					items.Set(rows)
					selected := ""
					if i := a.sidebarUI.selection; i >= 0 && i < len(rows) {
						selected = rows[i].Key
					}
					key.Set(selected)
					if reveal >= 0 && list.Valid() {
						list.ScrollTo(reveal, style.Center)
					}
				})
				if a.sidebarUI.focusList {
					// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
					list.AutoFocus()
					a.sidebarUI.focusList = false
				}
				list.OnShortcut(0, ui.KeyF2, func() {
					if id := a.selectedSidebarSession(items.Peek()); id != "" {
						a.startSidebarRename(id)
					}
				})
			}
		})
		// TODO(mygo 1.0): .Gap(design.Sidebar().FooterGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key("sidebar-footer").Role(ui.RoleGroup).Style(style.Height(54), style.Padding(10, 12), style.Justify(style.End), style.Gap(design.Sidebar().FooterGap), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): updateIconButton no longer takes a context: give the key to the element it makes with .Key
			updateIconButton(tr("Check for updates…")).
				Disabled(a.checkForUpdates == nil).OnClick(a.checkForUpdates)
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("smartphone", tr("Devices")).
				OnClick(a.openLocalPairing)
			// TODO(mygo 1.0): usageIconButton no longer takes a context: give the key to the element it makes with .Key
			usageIconButton(tr("Usage statistics")).OnClick(func() { a.navigate("settings/Usage statistics") })
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("settings", tr("Settings")).OnClick(func() { a.navigate("settings") })
		})
	})
}

// sidebarLeftInset shares the native close-button column across navigation,
// section headings, project icons and conversation status slots.
func sidebarLeftInset(bar ui.TitleBar) float32 {
	s := design.Sidebar()
	if bar.Left > 0 {
		// TrafficLightPosition has equal X/Y insets; the band midpoint is also
		// the close button center measured from the window's left edge.
		return max(0, bar.Height/2-s.RowPaddingX-s.IconSize/2)
	}
	return s.PaddingX
}

func (a *App) sidebarNavigation() {
	c := ui.Current()
	s := design.Sidebar()
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	bar := c.TitleBar()
	// TODO(mygo 1.0): .Padding(s.NavigationPaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("sidebar-primary-navigation").Style(style.Width(style.Fill), style.Dynamic(func() style.Attr {
		return style.Padding(s.NavigationPaddingY, s.PaddingX, s.NavigationPaddingY, sidebarLeftInset(bar.Get()))
	})).Children(func() {
		label := tr("New conversation")
		// TODO(mygo 1.0): controlSidebarRow no longer takes a context: give the key to the element it makes with .Key
		newConversation := controlSidebarRow(label, false).Key("sidebar-new-conversation").OnClick(a.newConversation)
		for _, shortcut := range a.state.Settings.Shortcuts {
			if shortcut.ID == "newSession" {
				newConversation.Description(paletteShortcut(shortcut.Keys))
				break
			}
		}
		newConversation.Children(func() {
			icon("add-circle", s.IconSize)
			ui.Text(label).Key("sidebar-new-conversation-label").Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).TooltipTruncated()
		})
		// TODO(mygo 1.0): controlSidebarRow no longer takes a context: give the key to the element it makes with .Key
		controlSidebarRow(tr("Teams"), a.route == "teams").Key("sidebar-teams").OnClick(func() { a.navigate("teams") }).Children(func() {
			icon("bot", s.IconSize)
			ui.Text(tr("Teams"))
		})
		controlSidebarRow(tr("Automations"), a.route == "automations").Key("sidebar-automations").OnClick(func() { a.navigate("automations") }).Children(func() {
			icon("action-play", s.IconSize)
			ui.Text(tr("Automations")).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		})
	})
	// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(a.palette.Border), style.NoShrink(true))
}

func (a *App) sidebarListToolbar() {
	c := ui.Current()
	// TODO(mygo 1.0): .Padding(sidebarLeftInset(c.TitleBar().Get()) + design.Sidebar().RowPaddingX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	bar := c.TitleBar()
	ui.Row().Key("sidebar-list-toolbar").Style(style.Width(style.Fill), style.Dynamic(func() style.Attr {
		return style.Padding(8, 8, 4, sidebarLeftInset(bar.Get())+design.Sidebar().RowPaddingX)
	}), style.Gap(2), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Conversation list")).Style(style.Grow(1), style.SingleLine(true), style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(500), style.TextColor(a.palette.Muted))
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("palette-search", tr("Search conversations")).
			OnClick(func() {
				a.paletteQuery = ""
				a.paletteVisibility().Set(true)
				a.commands.tab, a.commands.selected, a.commands.activeKey = 1, 0, ""
				a.refreshPaletteSearch()
			})
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("filter", tr("Sidebar view options")).
			Menu(a.sidebarViewMenu)
	})
}

func (a *App) sidebarSection(row sidebarRow) {
	projects := row.Key == "section:projects"
	grouped := row.Key == "section:grouped"
	closed := &a.sidebarUI.conversationsClosed
	if projects {
		closed = &a.sidebarUI.projectsClosed
	}
	// TODO(mygo 1.0): .MinHeight(design.Sidebar().HeaderHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key(row.Key).Style(style.Width(style.Fill), style.MinHeight(design.Sidebar().HeaderHeight), style.Margin(6, 0, 0, 0), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): controlSidebarHeading no longer takes a context: give the key to the element it makes with .Key
		controlSidebarHeading(a.sidebarHeaderText(row)).Expanded(!*closed).OnClick(func() {
			*closed = !*closed
			if projects && *closed {
				for _, project := range a.state.Projects {
					a.expanded["project:"+project.ID] = true
				}
			}
			a.refreshSidebarRows()
		}).
			Children(func() {
				ui.Text(a.sidebarHeaderText(row)).Style(style.SingleLine(true))
				if *closed {
					icon("alt-arrow-right", 12)
				}
			})
		if projects {
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("plus", tr("New project")).OnClick(a.openNewProject)
		}
		if row.Key == "section:conversations" || grouped {
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("plus", tr("New conversation")).OnClick(a.newConversation)
		}
		if grouped {
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("plus", tr("New group")).OnClick(a.createNewSessionGroup)
		}
	})
}

// createNewSessionGroup adds an empty group titled with ZCode's default name;
// the header's context menu renames it.
func (a *App) createNewSessionGroup() {
	a.dispatch(contracts.Command{Kind: "group.create", Text: a.t("New group")})
}

func (a *App) sidebarProjectRow(row sidebarRow) {
	offline := false
	var project contracts.Project
	found := false
	for _, p := range a.state.Projects {
		if p.ID != row.ProjectID {
			continue
		}
		project, found = p, true
		for _, device := range a.state.Devices {
			if device.ID == project.DeviceID && !deviceOnline(device) {
				offline = true
			}
		}
	}
	closed := a.expanded[row.Group]
	// TODO(mygo 1.0): controlSidebarProjectRow no longer takes a context: give the key to the element it makes with .Key
	container := controlSidebarProjectRow(row.Header, false, offline)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered := ui.NewSignal(false)
	preview := ui.NewSignal(false)
	c := ui.Current()
	var cancel func()
	container.OnHover(func(in bool) {
		hovered.Set(in)
		if cancel != nil {
			cancel()
			cancel = nil
		}
		if in {
			cancel = c.After(450*time.Millisecond, func() { preview.Set(true) })
		} else {
			preview.Set(false)
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	// The folder glyph itself carries the folded/open state; project rows show
	// no separate chevron.
	container.Children(func() {
		// TODO(mygo 1.0): controlSidebarProjectToggle no longer takes a context: give the key to the element it makes with .Key
		button := controlSidebarProjectToggle(row.Header).Expanded(!closed)
		if closed && row.Activity != sidebarActivityNone {
			button.Label(row.Header + ", " + tr(row.Activity.Label()))
		}
		button.OnClick(func() {
			a.expanded[row.Group] = !a.expanded[row.Group]
			a.refreshSidebarRows()
		}).Children(func() {
			if a.state.Settings.ShowIcons {
				folder := "folder"
				if !closed {
					folder = "folder-with-files"
				}
				icon(folder, design.Sidebar().IconSize)
			}
			ui.Text(row.Header).Style(style.SingleLine(true), style.MinWidth(0), style.Grow(1))
			if closed {
				a.sidebarProjectActivity(row)
			}
			if offline {
				ui.Box().Label(tr("Device offline")).Children(func() { icon("wifi-off", 12) })
			}
		})
		ui.Show(func() bool { return found && (hovered.Get() || container.FocusWithin()) }, func() {
			// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
			inlineIconButton("more-horizontal", tr("Project actions")).
				Menu(func(menu *ui.Menu) {
					menu.Item(tr("Rename project")).OnClick(func() {
						a.sidebarUI.renameProjectRequestID = ""
						a.sidebarUI.renameProjectError = ""
						a.sidebarUI.renameProjectFocus = false
						a.sidebarUI.renameProjectID = project.ID
						a.sidebarUI.renameProjectName = project.Name
						a.sidebarUI.dialogs().renameProject.Set(true)
					})
					if a.localProjectFolder(project) {
						menu.Item(tr("Open project folder")).OnClick(func() {
							a.openProjectFolder(project)
						})
					}
					menu.Separator()
					menu.Item(tr("Remove project")).OnClick(func() {
						a.sidebarUI.removeProject = project
						a.sidebarUI.dialogs().removeProject.Set(true)
					})
				})
			// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
			inlineIconButton("pen-new-square",
				fmt.Sprintf(tr("New conversation in %s"), row.Header)).
				OnClick(func() { a.newProjectConversation(row.ProjectID) })
		})
	})
	if found {
		infos := []sidebarHoverInfo{
			{Icon: "chat-round-line", Text: fmt.Sprintf(tr("%d chats"), row.Count)},
			{Icon: "folder", Text: project.Path, Mono: true},
		}
		// TODO(mygo 1.0): ui.TooltipBase takes the tip's text in 1.0, which also names the anchor for assistive technology: ui.TooltipBase(anchor, text, fn)
		ui.Show(preview.Get, func() {
			ui.AttachTo(container, ui.Placement{Side: ui.SideRight, Align: style.Center, Offset: 6}, func(tip ui.Element) {
				tip.PassThrough(true).Role(ui.RoleTooltip)
				controlSidebarHoverCard(row.Header, infos)
			})
		})
	}
}

// sidebarProjectActivity shows a folded group's single aggregated state in the
// same trailing slot conversation rows reserve for it, using those rows' own
// glyphs and semantic colours.
func (a *App) sidebarProjectActivity(row sidebarRow) {
	if row.Activity == sidebarActivityNone {
		return
	}
	label := tr(row.Activity.Label())
	// TODO(mygo 1.0): .Size(design.Sidebar().IconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Key("sidebar-project-activity:"+row.ProjectID).Style(style.Width(design.Sidebar().IconSize), style.Height(design.Sidebar().IconSize), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Label(label).Tooltip(label).Children(func() {
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch row.Activity {
		case sidebarActivityAwaiting:
			// TODO(mygo 1.0): .Background(a.palette.Warning) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(a.palette.Warning))
		case sidebarActivityErrored:
			// TODO(mygo 1.0): .TextColor(a.palette.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.TextColor(a.palette.Danger)).Children(func() { icon("close-circle", 12) })
		default:
			// TODO(mygo 1.0): .TextColor(a.palette.Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Spinner().Style(style.Width(12), style.Height(12), style.TextColor(a.palette.Accent))
		}
	})
}

func (a *App) sidebarConversationContent(row sidebarRow) {
	switch {
	case row.Empty:
		// TODO(mygo 1.0): controlSidebarEmptyRow no longer takes a context: give the key to the element it makes with .Key
		controlSidebarEmptyRow(a.sidebarEmptyText(row))
	case row.More:
		// TODO(mygo 1.0): controlSidebarMoreRow no longer takes a context: give the key to the element it makes with .Key
		controlSidebarMoreRow(tr("Show more")).OnClick(func() {
			if a.sidebarUI.limits == nil {
				a.sidebarUI.limits = make(map[string]int)
			}
			a.sidebarUI.limits[row.Group] = max(design.Sidebar().PageSize, a.sidebarUI.limits[row.Group]) + design.Sidebar().PageSize
			a.refreshSidebarRows()
		}).Children(func() { ui.Text(tr("Show more")) })
	default:
		a.sessionRow(row.Session)
	}
}
