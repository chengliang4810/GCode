package desktop

import (
	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var sidebarSessionMenuIcons = func() map[string]*mygo.MenuIcon {
	icons := make(map[string]*mygo.MenuIcon)
	for _, name := range []string{
		"pen", "pin", "folder", "minus", "git-branch", "laptop", "worktree", "copy",
		"document", "tag", "list", "archive-minimalistic", "trash-bin-minimalistic",
	} {
		menuIcon, err := mygo.NewMenuIconSVG(assets.Icon(name), true)
		if err == nil {
			icons[name] = menuIcon
		}
	}
	return icons
}()

func (a *App) sessionRow(session contracts.Session) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("sidebar-session:" + session.ID)
	settings := a.state.Settings
	renameActive := a.sidebarUI.renameID == session.ID
	renameError := renameActive && a.sidebarUI.renameError != ""
	rowHeight := design.Sidebar().RowHeight
	var row ui.Element
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if renameActive {
		rowHeight += max(0, design.TextSize(design.TextBase)-design.TextBase) * 1.5
		if renameError {
			rowHeight += design.TextSize(design.TextSmall)*1.5 + 4
		}
		// Button roles are leaves in the accessibility tree. The editor and
		// its error therefore need a neutral row container while editing so
		// keyboard and screen-reader users can reach them.
		// TODO(mygo 1.0): .Height(rowHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row = styleSidebarRow(ui.Row(), session.Title, a.sessionID == session.ID).
			Style(s.Height(rowHeight))
	} else {
		row = controlSidebarConversationRow(session.Title, sidebarConversationStyle{
			Selected: a.sessionID == session.ID,
		})
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered := row.Hovered()
	// TODO(mygo 1.0): DoubleClicked() is gone: use .OnPointer and the event's click count
	if row.DoubleClicked() && !renameActive {
		a.startSidebarRename(session.ID)
	}
	renaming := renameActive
	row.OnClick(func() {
		if !renaming {
			a.navigate("chat/" + session.ID)
		}
	})
	row.ContextMenu(func(menu *ui.Menu) {
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if !renameActive && menu.Item(tr("Rename")).Icon(sidebarSessionMenuIcons["pen"]).Chosen() {
			a.startSidebarRename(session.ID)
		}
		pinLabel := "Pin"
		if session.Pinned {
			pinLabel = "Unpin"
		}
		menu.Item(tr(pinLabel)).Icon(sidebarSessionMenuIcons["pin"]).OnClick(func() {
			pin := !session.Pinned
			target := session
			target.Pinned = pin
			a.revealSidebarSession(target)
			a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: session.ID, Pinned: &pin}})
		})
		if len(a.state.SessionGroups) > 0 || session.GroupID != "" {
			menu.Submenu(tr("Move to group"), func(menu *ui.Menu) {
				for _, group := range a.orderedSessionGroups() {
					group := group
					menu.Item(group.Title).Icon(sidebarSessionMenuIcons["folder"]).Checked(session.GroupID == group.ID).OnClick(func() {
						a.assignSidebarSessionGroup(session.ID, group.ID)
					})
				}
				// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
				if session.GroupID != "" && menu.Item(tr("Remove from group")).Icon(sidebarSessionMenuIcons["minus"]).Chosen() {
					a.assignSidebarSessionGroup(session.ID, "")
				}
			}).Icon(sidebarSessionMenuIcons["folder"])
		}
		menu.Separator()
		if a.canBranchSession(session) {
			// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
			if a.canBranchSessionWorktree(session) {
				menu.Submenu(tr("Branch chat"), func(menu *ui.Menu) {
					menu.Item(tr("Branch chat")).Icon(sidebarSessionMenuIcons["laptop"]).OnClick(func() {
						a.branchSession(session, false)
					})
					menu.Item(tr("Branch chat in a new worktree")).Icon(sidebarSessionMenuIcons["worktree"]).OnClick(func() {
						a.branchSession(session, true)
					})
				}).Icon(sidebarSessionMenuIcons["git-branch"])
			} else if menu.Item(tr("Branch chat")).Icon(sidebarSessionMenuIcons["git-branch"]).Chosen() {
				a.branchSession(session, false)
			}
		}
		menu.Submenu(tr("Copy"), func(menu *ui.Menu) {
			// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			services := c.Services()
			menu.Item(tr("Copy title")).Icon(sidebarSessionMenuIcons["document"]).OnClick(func() {
				services.WriteClipboard(session.Title)
			})
			menu.Item(tr("Copy session ID")).Icon(sidebarSessionMenuIcons["tag"]).OnClick(func() {
				services.WriteClipboard(session.ID)
			})
			menu.Item(tr("Copy session link")).Icon(sidebarSessionMenuIcons["copy"]).OnClick(func() {
				ref := contracts.PromptReference{Kind: "session", ID: session.ID, Label: session.Title}
				services.WriteClipboard(ref.Markdown())
			})
			// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
			if session.Branch != "" && menu.Item(tr("Copy branch")).Icon(sidebarSessionMenuIcons["git-branch"]).Chosen() {
				services.WriteClipboard(session.Branch)
			}
		}).Icon(sidebarSessionMenuIcons["copy"])
		menu.Separator()
		menu.Item(tr("Archive")).Icon(sidebarSessionMenuIcons["archive-minimalistic"]).OnClick(func() {
			a.archiveSidebarSession(session.ID)
		})
		menu.Separator()
		// TODO(mygo 1.0): this handler changes a.sidebarUI.deleteID, a.sidebarUI.deleteOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		menu.Item(tr("Delete")).Icon(sidebarSessionMenuIcons["trash-bin-minimalistic"]).OnClick(func() {
			a.sidebarUI.deleteID = session.ID
			a.sidebarUI.deleteOpen = true
		})
	})
	team, hasTeam := a.teamForSession(session.ID)
	if hasTeam {
		row.Label(session.Title + ", " + tr("Team") + ": " + tr(teamStatusLabel(team.Status)))
	}
	row.Children(func() {
		// TODO(mygo 1.0): .Height(rowHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(s.Fill), s.Height(rowHeight), s.Gap(8), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): .Width(design.Sidebar().ConversationLeadingWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(design.Sidebar().ConversationLeadingWidth), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if hasTeam {
					a.sidebarTeamStatus(team)
				} else if foldedActivity(session) != sidebarActivityNone || session.Unread {
					a.sidebarStatusGlyph(session)
				}
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if renaming {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep a.sidebarUI.renameTitle in a *ui.Signal and pass it
					input := ui.TextInputBase(&a.sidebarUI.renameTitle).OnSubmit(a.commitSidebarRename).Label(tr("Session name")).Style(s.Width(s.Fill), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase))).OnShortcut(0, ui.KeyEscape, func() { a.cancelSidebarRename(session.ID) })
					if a.sidebarUI.focusRename {
						// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
						input.Focus().SetTextSelection(0, len([]rune(a.sidebarUI.renameTitle)))
						a.sidebarUI.focusRename = false
						// TODO(mygo 1.0): .ScrollIntoView takes ui.ScrollIntoViewOptions{Align: …} in 1.0 (zero: as little as shows it) and returns nothing
						row.ScrollIntoView()
					}
					if renameError {
						message := tr("Rename failed")
						ui.Row().Key("sidebar-rename-error:"+session.ID).Role(ui.RoleAlert).Label(message).Description(a.sidebarUI.renameError).Style(s.Width(s.Fill), s.MinWidth(0)).Children(func() {
							// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(message).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Danger))).Tooltip(a.sidebarUI.renameError)
						})
					}
				})
			} else {
				ui.Text(session.Title).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500))
				a.sidebarSessionCorner(session, hovered)
			}
		})
	})
	if renaming {
		return
	}
	// The compact row shows the title only; location, branch and activity
	// surface in the shared hover card.
	infos := []sidebarHoverInfo{{Icon: "folder", Text: a.projectNameFor(session.ProjectID) + " @ " + a.deviceNameFor(session.DeviceID)}}
	if hasTeam {
		infos = append(infos, sidebarHoverInfo{Icon: "bot", Text: tr("Team") + ": " + tr(teamStatusLabel(team.Status))})
	}
	if session.Branch != "" {
		infos = append(infos, sidebarHoverInfo{Icon: "git-branch", Text: session.Branch, Mono: true})
	}
	infos = append(infos, sidebarHoverInfo{Icon: "clock-circle", Text: relativeAge(session.UpdatedAt, a.now(), settings.General.Language)})
	// TODO(mygo 1.0): ui.TooltipBase takes the tip's text in 1.0, which also names the anchor for assistive technology: ui.TooltipBase(anchor, text, fn)
	ui.TooltipBase(row, func(tip ui.Element) {
		// The card reads beside the row it describes, at that row's own
		// height, not above it nor anywhere else in the window.
		// TODO(mygo 1.0): .MarginStart is an attribute now: put s.MarginStart(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AttachTo is not in 1.0: see docs/ui/migration.md
		tip.AttachTo(row, s.AnchorEnd, s.AnchorStart).MarginStart(6)
		tip.Children(func() {
			controlSidebarHoverCard(session.Title, infos)
		})
	})
}

func (a *App) sidebarStatusGlyph(session contracts.Session) {
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch foldedActivity(session) {
	case sidebarActivityWorking:
		// TODO(mygo 1.0): .TextColor(a.palette.Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(a.palette.Accent))
	case sidebarActivityAwaiting:
		// TODO(mygo 1.0): .Background(a.palette.Warning) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(a.palette.Warning))
	case sidebarActivityErrored:
		// TODO(mygo 1.0): .TextColor(a.palette.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.TextColor(a.palette.Danger)).Children(func() { icon("close-circle", 12) })
	default:
		if session.Unread {
			// TODO(mygo 1.0): .Background(a.palette.Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(a.palette.Accent))
		}
	}
}

func (a *App) sidebarSessionCorner(session contracts.Session, hovered bool) {
	// TODO(mygo 1.0): .MinWidth(design.Sidebar().ConversationTrailingWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.MinWidth(design.Sidebar().ConversationTrailingWidth), s.NoShrink(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
		if hovered {
			// 按钮的读屏名字用会话标题定位对话，会话编号不念给用户。
			label := tr("Archive session")
			if session.Title != "" {
				label += " " + session.Title
			}
			inlineIconButton("archive-minimalistic", label).Tooltip(tr("Archive session")).OnClick(func() { a.archiveSidebarSession(session.ID) })
		} else {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(relativeAge(session.UpdatedAt, a.now(), a.state.Settings.General.Language)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.FontFeatures("tnum"))
		}
	})
}
