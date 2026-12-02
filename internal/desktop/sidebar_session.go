package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func (a *App) sessionRow(c *ui.Context, session contracts.Session) {
	c.Key("sidebar-session:" + session.ID)
	settings := a.state.Settings
	row := controlSidebarConversationRow(c, session.Title, sidebarConversationStyle{
		Selected: a.sessionID == session.ID,
	})
	hovered := row.Hovered()
	if row.DoubleClicked() {
		a.startSidebarRename(session.ID)
	}
	renaming := a.sidebarUI.renameID == session.ID
	row.OnClick(func() {
		if !renaming {
			a.navigate("chat/" + session.ID)
		}
	})
	row.ContextMenu(func(menu *ui.Menu) {
		if menu.Item(tr(c, "Rename")).Chosen() {
			a.startSidebarRename(session.ID)
		}
		pinLabel := "Pin"
		if session.Pinned {
			pinLabel = "Unpin"
		}
		if menu.Item(tr(c, pinLabel)).Chosen() {
			pin := !session.Pinned
			target := session
			target.Pinned = pin
			a.revealSidebarSession(target)
			a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: session.ID, Pinned: &pin}})
		}
		if menu.Item(tr(c, "Archive")).Chosen() {
			a.archiveSidebarSession(session.ID)
		}
		if a.canBranchSession(session) {
			if menu.Item(tr(c, "Branch chat")).Chosen() {
				a.branchSession(session, false)
			}
			if menu.Item(tr(c, "Branch chat in a new worktree")).Disabled(!a.canBranchSessionWorktree(session)).Chosen() {
				a.branchSession(session, true)
			}
		}
		if menu.Item(tr(c, "Copy title")).Chosen() {
			c.Services().WriteClipboard(session.Title)
		}
		if menu.Item(tr(c, "Copy session ID")).Chosen() {
			c.Services().WriteClipboard(session.ID)
		}
		if menu.Item(tr(c, "Copy branch")).Disabled(session.Branch == "").Chosen() {
			c.Services().WriteClipboard(session.Branch)
		}
		if len(a.state.SessionGroups) > 0 || session.GroupID != "" {
			menu.Submenu(tr(c, "Move to group"), func(menu *ui.Menu) {
				for _, group := range a.orderedSessionGroups() {
					group := group
					if menu.Item(group.Title).Checked(session.GroupID == group.ID).Chosen() {
						a.assignSidebarSessionGroup(session.ID, group.ID)
					}
				}
				if menu.Item(tr(c, "Remove from group")).Disabled(session.GroupID == "").Chosen() {
					a.assignSidebarSessionGroup(session.ID, "")
				}
			})
		}
		unreadLabel := "Mark unread"
		if session.Unread {
			unreadLabel = "Mark read"
		}
		if menu.Item(tr(c, unreadLabel)).Chosen() {
			value := !session.Unread
			a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: session.ID, Unread: &value}})
		}
		if a.state.Settings.General.CallTrajectoryEnabled && menu.Item(tr(c, "Call trajectory")).Chosen() {
			a.openModelTrajectory(session.ID)
		}
		menu.Separator()
		if menu.Item(tr(c, "Delete")).Chosen() {
			a.sidebarUI.deleteID = session.ID
			a.sidebarUI.deleteOpen = true
		}
	})
	team, hasTeam := a.teamForSession(session.ID)
	if hasTeam {
		row.Label(session.Title + ", " + tr(c, "Team") + ": " + tr(c, teamStatusLabel(team.Status)))
	}
	row.Children(func() {
		ui.Row(c).FillWidth().Height(design.Sidebar().RowHeight).Gap(8).MinWidth(0).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(design.Sidebar().ConversationLeadingWidth).Shrink(0).Center().Children(func() {
				if hasTeam {
					a.sidebarTeamStatus(c, team)
				} else if foldedActivity(session) != sidebarActivityNone || session.Unread {
					a.sidebarStatusGlyph(c, session)
				}
			})
			if renaming {
				input := ui.TextInputBase(c, &a.sidebarUI.renameTitle).Label(tr(c, "Session name")).Grow(1).MinWidth(0).FontSize(design.TextSize(c, design.TextBase)).OnSubmit(a.commitSidebarRename).OnShortcut(0, ui.KeyEscape, func() { a.sidebarUI.renameID = "" })
				if a.sidebarUI.focusRename {
					input.Focus().SetTextSelection(0, len([]rune(a.sidebarUI.renameTitle)))
					a.sidebarUI.focusRename = false
					row.ScrollIntoView()
				}
			} else {
				ui.Text(c, session.Title).Grow(1).MinWidth(0).SingleLine().FontSize(design.TextSize(c, design.TextBase)).FontWeight(500)
			}
			a.sidebarSessionCorner(c, session, hovered)
		})
	})
	// The compact row shows the title only; location, branch and activity
	// surface in the shared hover card.
	infos := []sidebarHoverInfo{{Icon: "folder", Text: a.projectNameFor(session.ProjectID) + " @ " + a.deviceNameFor(session.DeviceID)}}
	if hasTeam {
		infos = append(infos, sidebarHoverInfo{Icon: "bot", Text: tr(c, "Team") + ": " + tr(c, teamStatusLabel(team.Status))})
	}
	if session.Branch != "" {
		infos = append(infos, sidebarHoverInfo{Icon: "git-branch", Text: session.Branch, Mono: true})
	}
	infos = append(infos, sidebarHoverInfo{Icon: "clock-circle", Text: relativeAge(session.UpdatedAt, a.now(), settings.General.Language)})
	ui.TooltipBase(c, row, func(tip ui.Element) {
		// The card reads beside the row it describes, at that row's own
		// height, not above it nor anywhere else in the window.
		tip.AttachTo(row, ui.AnchorEnd, ui.AnchorStart).MarginStart(6)
		tip.Children(func() {
			controlSidebarHoverCard(c, session.Title, infos)
		})
	})
}

func (a *App) sidebarStatusGlyph(c *ui.Context, session contracts.Session) {
	switch foldedActivity(session) {
	case sidebarActivityWorking:
		ui.Spinner(c).Size(12, 12).TextColor(a.palette.Accent)
	case sidebarActivityAwaiting:
		ui.Box(c).Size(6, 6).Radius(3).Background(a.palette.Warning)
	case sidebarActivityErrored:
		ui.Box(c).TextColor(a.palette.Danger).Children(func() { icon(c, "close-circle", 12) })
	default:
		if session.Unread {
			ui.Box(c).Size(6, 6).Radius(3).Background(a.palette.Accent)
		}
	}
}

func (a *App) sidebarSessionCorner(c *ui.Context, session contracts.Session, hovered bool) {
	ui.Row(c).MinWidth(design.Sidebar().ConversationTrailingWidth).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
		if hovered {
			// 按钮的读屏名字用会话标题定位对话，会话编号不念给用户。
			label := tr(c, "Archive session")
			if session.Title != "" {
				label += " " + session.Title
			}
			inlineIconButton(c, "archive-minimalistic", label).Tooltip(tr(c, "Archive session")).OnClick(func() { a.archiveSidebarSession(session.ID) })
		} else {
			ui.Text(c, relativeAge(session.UpdatedAt, a.now(), a.state.Settings.General.Language)).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).FontFeatures("tnum")
		}
	})
}
