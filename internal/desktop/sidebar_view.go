package desktop

import (
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"time"
)

func (a *App) sidebarView() {
	c := ui.Current()
	sidebar := ui.Column().Label(tr("Session sidebar")).Style(style.Width(style.Fill), style.Height(style.Fill))
	if !a.usesWorkspaceCard() {
		sidebar.Style(style.Background(design.SidebarTone(a.palette)))
	}
	sidebar.Children(func() {
		bar := c.TitleBar()
		ui.Row().Key("sidebar-titlebar").Style(style.Dynamic(func() style.Attr {
			title := bar.Get()
			return style.Of(style.Height(titlebarLayoutHeight(title)), style.Padding(titlebarTopPadding(title), 8, 0, titlebarNavigationLeft(title)))
		}), style.Gap(4), style.Align(style.Center)).DragWindow().Children(func() {
			a.sidebarToggle(true)
			iconButton("alt-arrow-left", tr("Back")).Key("sidebar-back").Disabled(a.historyIndex <= 0).OnClick(func() { a.back(-1) })
			iconButton("alt-arrow-right", tr("Forward")).Key("sidebar-forward").Disabled(a.historyIndex+1 >= len(a.history)).OnClick(func() { a.back(1) })
			ui.Spacer()
			ui.Show(func() bool { return a.routeSignal().Get() == "settings" }, func() {
				iconButton("plus", tr("New conversation")).OnClick(a.newConversation)
			})
		})
		// MyGo binds Reorder when the list is mounted. Switching to the
		// timeline must also remove its drag gesture and insertion line.
		type sidebarMode struct{ settings, timeline bool }
		ui.DynamicOn(func() sidebarMode {
			if a.routeSignal().Get() == "settings" {
				return sidebarMode{settings: true}
			}
			a.sidebarUI.updates().Get()
			return sidebarMode{timeline: a.state.Settings.SidebarGrouping == "timeline"}
		}, func(mode sidebarMode) {
			if mode.settings {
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
				list := ui.List(items, func(row sidebarRow) string {
					// Project and pagination actions have their own focusable button.
					if row.Project || row.More {
						return "list-item:" + row.Key
					}
					return row.Key
				}, func(row sidebarRow, native ui.ListRow) {
					if !mode.timeline {
						native.Element().DragLook(designsystem.DragLift())
						if row.Session.ID != "" {
							native.Element().OnDragging(func(held bool) {
								if held {
									a.sidebarUI.conversationDrag().Set(row.Session.ID)
								} else {
									a.endSidebarDrag()
								}
							})
							// A fast release can arrive before the next frame mounts the preview.
							native.Element().OnDragMissed(func(at ui.Point) { a.sidebarConversationAt(row.Session, at, true) })
						}
					} else if row.Session.ID != "" {
						native.Element().DragFrom(func() any { return a.sidebarConversationDrag(row.Session) }).OnDragging(func(held bool) {
							if held {
								a.sidebarUI.conversationDrag().Set(row.Session.ID)
							} else {
								a.endSidebarDrag()
							}
						})
					}
					i := native.Index()
					if row.Inset {
						// Indent the nested row by shrinking its box, not by
						// shifting it: a margin moves a full-width row past the
						// list's right padding, so its wash ran to the sidebar's
						// edge while top-level rows stopped short.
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
				list.MoveAnimation(designsystem.RowMotion()).RowStyle(style.Hover(style.Background(style.Transparent)))
				dropIndex := -1
				list.RowLabel(func(row sidebarRow) string {
					if row.Empty {
						return a.sidebarEmptyText(row)
					}
					if row.Header != "" {
						return a.sidebarHeaderText(row)
					}
					return row.Session.Title
				})
				if !mode.timeline {
					list.Reorder(func(from []int, to int) {
						if len(from) == 1 {
							dropIndex = from[0]
						}
						a.reorderSidebarRows(items.Peek(), from, to)
					})
				}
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
					list.ScrollTo(reveal, style.Center)
				}
				ui.Watch(a.sidebarUI.updates().Get, func(revision, previous uint64) {
					if revision == previous {
						return
					}
					rows := a.sidebarRows()
					reveal := a.prepareSidebarList(rows)
					if old := items.Peek(); dropIndex >= 0 && dropIndex < len(rows) && len(old) == len(rows) && rows[dropIndex].Key != old[dropIndex].Key {
						// The user already carried the row to its destination.
						c.DisableAnimations()
					}
					dropIndex = -1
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
		ui.Row().Key("sidebar-footer").Role(ui.RoleGroup).Label(tr("Sidebar actions")).Style(style.Height(54), style.Padding(10, 12, 0, 12), style.Gap(design.Sidebar().FooterGap), style.Align(style.Center)).Children(func() {
			// Keep the pressed action mounted when a panel finishes closing.
			press := func(down bool) {
				a.sidebarUI.footerPressed = down
				if !down && a.sidebarUI.footerLayoutPending {
					ui.Current().Post(func() {
						if a.sidebarUI.footerLayoutPending {
							a.refreshPanelLayout()
						}
					})
				}
			}
			ui.OnCleanup(func() { a.sidebarUI.footerPressed, a.sidebarUI.footerLayoutPending = false, false })
			iconButton("settings", tr("Settings")).Key("sidebar-settings").OnPress(press).OnClick(func() { a.navigate("settings") })
			usageIconButton(tr("Usage statistics")).Key("sidebar-usage").OnPress(press).OnClick(func() { a.navigate("settings/Usage statistics") })
			iconButton("smartphone", tr("Devices")).Key("sidebar-devices").
				OnClick(a.openLocalPairing)
			ui.DynamicOn(a.updateStatus.Get, func(status UpdateStatus) {
				a.updateIconButton(status).Key("sidebar-updates").
					Disabled(a.checkForUpdates == nil).OnClick(a.checkForUpdates)
			})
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
	bar := c.TitleBar()
	rowContent := func(children func()) {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(8), style.Align(style.Center)).Children(children)
	}
	ui.Column().Key("sidebar-primary-navigation").Style(style.Width(style.Fill), style.Dynamic(func() style.Attr {
		return style.Padding(s.NavigationPaddingY, s.PaddingX, s.NavigationPaddingY, sidebarLeftInset(bar.Get()))
	})).Children(func() {
		label := tr("New conversation")
		newConversation := controlSidebarRow(label, false).Key("sidebar-new-conversation").OnClick(a.newConversation)
		newConversation.OnDrop(func(drag boardCardDrag, _ ui.Point) { a.dropBoardCard(drag, "") })
		for _, shortcut := range a.state.Settings.Shortcuts {
			if shortcut.ID == "newSession" {
				newConversation.Description(paletteShortcut(shortcut.Keys))
				break
			}
		}
		newConversation.Children(func() {
			rowContent(func() {
				icon("add-circle", s.IconSize)
				ui.Text(label).Key("sidebar-new-conversation-label").Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).TooltipTruncated()
			})
		})
		for _, page := range []struct{ route, label, glyph string }{
			{"boards", "Boards", "checklist"},
			{"legion", "Legion", "bot"},
			{"automations", "Automations", "action-play"},
		} {
			controlSidebarRow(tr(page.label), a.route == page.route).Key("sidebar-" + page.route).OnClick(func() { a.navigate(page.route) }).Children(func() {
				rowContent(func() {
					icon(page.glyph, s.IconSize)
					ui.Text(tr(page.label)).Key("sidebar-"+page.route+"-label").Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).TooltipTruncated()
				})
			})
		}
	})
	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(a.palette.Border), style.NoShrink(true))
}

func (a *App) sidebarListToolbar() {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Row().Key("sidebar-list-toolbar").Style(style.Width(style.Fill), style.Dynamic(func() style.Attr {
		return style.Padding(8, 8, 4, sidebarLeftInset(bar.Get())+design.Sidebar().RowPaddingX)
	}), style.Gap(2), style.Align(style.Center)).Children(func() {
		ui.Text(tr("Conversation list")).Style(style.Grow(1), style.SingleLine(true), style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(500), style.TextColor(a.palette.Muted))
		iconButton("palette-search", tr("Search conversations")).Key("sidebar-search").
			OnClick(func() {
				a.paletteQuery = ""
				a.paletteVisibility().Set(true)
				a.commands.tab, a.commands.selected, a.commands.activeKey = 1, 0, ""
				a.refreshPaletteSearch()
			})
		iconButton("filter", tr("Sidebar view options")).Key("sidebar-view-options").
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
	ui.Row().Key(row.Key).Style(style.Width(style.Fill), style.MinHeight(design.Sidebar().HeaderHeight), style.Margin(6, 0, 0, 0), style.Align(style.Center)).Children(func() {
		controlSidebarHeading(a.sidebarHeaderText(row)).Key(row.Key + ":toggle").Expanded(!*closed).OnClick(func() {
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
			iconButton("plus", tr("New project")).Key("sidebar-add-project").OnClick(a.openNewProject)
		}
		if row.Key == "section:conversations" || grouped {
			iconButton("plus", tr("New conversation")).Key("sidebar-add-conversation").OnClick(a.newConversation)
		}
		if grouped {
			iconButton("plus", tr("New group")).Key("sidebar-add-group").OnClick(a.createNewSessionGroup)
		}
	})
}

// createNewSessionGroup adds an empty group titled with ZCode's default name;
// the header's context menu renames it.
func (a *App) createNewSessionGroup() {
	a.dispatch(contracts.CreateGroup{Text: a.t("New group")})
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
	container := controlSidebarProjectRow(row.Header, false, offline).Key("sidebar-project-row:" + row.ProjectID)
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
		button := controlSidebarProjectToggle(row.Header).Key(row.Key).Expanded(!closed)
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
			inlineIconButton("more-horizontal", tr("Project actions")).Key("sidebar-project-actions:" + row.ProjectID).
				Menu(func(menu *ui.Menu) {
					designsystem.Menu(menu)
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
			inlineIconButton("pen-new-square",
				fmt.Sprintf(tr("New conversation in %s"), row.Header)).Key("sidebar-project-new-conversation:" + row.ProjectID).
				OnClick(func() { a.newProjectConversation(row.ProjectID) })
		})
	})
	if found {
		infos := []sidebarHoverInfo{
			{Icon: "chat-round-line", Text: fmt.Sprintf(tr("%d chats"), row.Count)},
			{Icon: "folder", Text: project.Path, Mono: true},
		}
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
	ui.Box().Key("sidebar-project-activity:"+row.ProjectID).Style(style.Width(design.Sidebar().IconSize), style.Height(design.Sidebar().IconSize), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Label(label).Tooltip(label).Children(func() {
		switch row.Activity {
		case sidebarActivityAwaiting:
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(a.palette.Warning))
		case sidebarActivityErrored:
			ui.Box().Style(style.TextColor(a.palette.Danger)).Children(func() { icon("close-circle", 12) })
		default:
			ui.Spinner().Style(style.Width(12), style.Height(12), style.TextColor(a.palette.Accent))
		}
	})
}

func (a *App) sidebarConversationContent(row sidebarRow) {
	switch {
	case row.Empty:
		controlSidebarEmptyRow(a.sidebarEmptyText(row)).Key("sidebar-empty:" + row.Group)
	case row.More:
		controlSidebarMoreRow(tr("Show more")).Key(row.Key).OnClick(func() {
			if a.sidebarUI.limits == nil {
				a.sidebarUI.limits = make(map[string]int)
			}
			a.sidebarUI.limits[row.Group] = max(design.Sidebar().PageSize, a.sidebarUI.limits[row.Group]) + design.Sidebar().PageSize
			a.refreshSidebarRows()
		}).Children(func() { ui.Text(tr("Show more")) })
	default:
		a.sessionRow(row.Session, row.Group == "project:"+row.Session.ProjectID)
	}
}
