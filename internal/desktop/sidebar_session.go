package desktop

import (
	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo"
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

func (a *App) sessionRow(c *ui.Context, session contracts.Session) {
	c.Key("sidebar-session:" + session.ID)
	settings := a.state.Settings
	renameActive := a.sidebarUI.renameID == session.ID
	renameError := renameActive && a.sidebarUI.renameError != ""
	rowHeight := design.Sidebar().RowHeight
	var row ui.Element
	if renameActive {
		rowHeight += max(0, design.TextSize(c, design.TextBase)-design.TextBase) * 1.5
		if renameError {
			rowHeight += design.TextSize(c, design.TextSmall)*1.5 + 4
		}
		// Button roles are leaves in the accessibility tree. The editor and
		// its error therefore need a neutral row container while editing so
		// keyboard and screen-reader users can reach them.
		row = styleSidebarRow(c, ui.Row(c), session.Title, a.sessionID == session.ID).
			Height(rowHeight)
	} else {
		row = controlSidebarConversationRow(c, session.Title, sidebarConversationStyle{
			Selected: a.sessionID == session.ID,
		})
	}
	hovered := row.Hovered()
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
		if !renameActive && menu.Item(tr(c, "Rename")).Icon(sidebarSessionMenuIcons["pen"]).Chosen() {
			a.startSidebarRename(session.ID)
		}
		pinLabel := "Pin"
		if session.Pinned {
			pinLabel = "Unpin"
		}
		if menu.Item(tr(c, pinLabel)).Icon(sidebarSessionMenuIcons["pin"]).Chosen() {
			pin := !session.Pinned
			target := session
			target.Pinned = pin
			a.revealSidebarSession(target)
			a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: session.ID, Pinned: &pin}})
		}
		if len(a.state.SessionGroups) > 0 || session.GroupID != "" {
			menu.Submenu(tr(c, "Move to group"), func(menu *ui.Menu) {
				for _, group := range a.orderedSessionGroups() {
					group := group
					if menu.Item(group.Title).Icon(sidebarSessionMenuIcons["folder"]).Checked(session.GroupID == group.ID).Chosen() {
						a.assignSidebarSessionGroup(session.ID, group.ID)
					}
				}
				if session.GroupID != "" && menu.Item(tr(c, "Remove from group")).Icon(sidebarSessionMenuIcons["minus"]).Chosen() {
					a.assignSidebarSessionGroup(session.ID, "")
				}
			}).Icon(sidebarSessionMenuIcons["folder"])
		}
		menu.Separator()
		if a.canBranchSession(session) {
			if a.canBranchSessionWorktree(session) {
				menu.Submenu(tr(c, "Branch chat"), func(menu *ui.Menu) {
					if menu.Item(tr(c, "Branch chat")).Icon(sidebarSessionMenuIcons["laptop"]).Chosen() {
						a.branchSession(session, false)
					}
					if menu.Item(tr(c, "Branch chat in a new worktree")).Icon(sidebarSessionMenuIcons["worktree"]).Chosen() {
						a.branchSession(session, true)
					}
				}).Icon(sidebarSessionMenuIcons["git-branch"])
			} else if menu.Item(tr(c, "Branch chat")).Icon(sidebarSessionMenuIcons["git-branch"]).Chosen() {
				a.branchSession(session, false)
			}
		}
		menu.Submenu(tr(c, "Copy"), func(menu *ui.Menu) {
			services := c.Services()
			if menu.Item(tr(c, "Copy title")).Icon(sidebarSessionMenuIcons["document"]).Chosen() {
				services.WriteClipboard(session.Title)
			}
			if menu.Item(tr(c, "Copy session ID")).Icon(sidebarSessionMenuIcons["tag"]).Chosen() {
				services.WriteClipboard(session.ID)
			}
			if menu.Item(tr(c, "Copy session link")).Icon(sidebarSessionMenuIcons["copy"]).Chosen() {
				ref := contracts.PromptReference{Kind: "session", ID: session.ID, Label: session.Title}
				services.WriteClipboard(ref.Markdown())
			}
			if session.Branch != "" && menu.Item(tr(c, "Copy branch")).Icon(sidebarSessionMenuIcons["git-branch"]).Chosen() {
				services.WriteClipboard(session.Branch)
			}
		}).Icon(sidebarSessionMenuIcons["copy"])
		if a.state.Settings.General.CallTrajectoryEnabled && menu.Item(tr(c, "Call trajectory")).Icon(sidebarSessionMenuIcons["list"]).Chosen() {
			a.openModelTrajectory(session.ID)
		}
		menu.Separator()
		if menu.Item(tr(c, "Archive")).Icon(sidebarSessionMenuIcons["archive-minimalistic"]).Chosen() {
			a.archiveSidebarSession(session.ID)
		}
		menu.Separator()
		if menu.Item(tr(c, "Delete")).Icon(sidebarSessionMenuIcons["trash-bin-minimalistic"]).Chosen() {
			a.sidebarUI.deleteID = session.ID
			a.sidebarUI.deleteOpen = true
		}
	})
	team, hasTeam := a.teamForSession(session.ID)
	if hasTeam {
		row.Label(session.Title + ", " + tr(c, "Team") + ": " + tr(c, teamStatusLabel(team.Status)))
	}
	row.Children(func() {
		ui.Row(c).FillWidth().Height(rowHeight).Gap(8).MinWidth(0).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(design.Sidebar().ConversationLeadingWidth).Shrink(0).Center().Children(func() {
				if hasTeam {
					a.sidebarTeamStatus(c, team)
				} else if foldedActivity(session) != sidebarActivityNone || session.Unread {
					a.sidebarStatusGlyph(c, session)
				}
			})
			if renaming {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					input := ui.TextInputBase(c, &a.sidebarUI.renameTitle).Label(tr(c, "Session name")).FillWidth().MinWidth(0).FontSize(design.TextSize(c, design.TextBase)).OnSubmit(a.commitSidebarRename).OnShortcut(0, ui.KeyEscape, func() { a.cancelSidebarRename(session.ID) })
					if a.sidebarUI.focusRename {
						input.Focus().SetTextSelection(0, len([]rune(a.sidebarUI.renameTitle)))
						a.sidebarUI.focusRename = false
						row.ScrollIntoView()
					}
					if renameError {
						message := tr(c, "Rename failed")
						ui.Row(c.Key("sidebar-rename-error:" + session.ID)).Role(ui.RoleAlert).Label(message).Description(a.sidebarUI.renameError).FillWidth().MinWidth(0).Children(func() {
							ui.Text(c, message).FillWidth().SingleLine().FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Readable(a.palette.Danger)).Tooltip(a.sidebarUI.renameError)
						})
					}
				})
			} else {
				ui.Text(c, session.Title).Grow(1).MinWidth(0).SingleLine().FontSize(design.TextSize(c, design.TextBase)).FontWeight(500)
				a.sidebarSessionCorner(c, session, hovered)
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
