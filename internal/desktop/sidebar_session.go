package desktop

import (
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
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
	type rowState struct {
		editing, selected, inPane bool
		failure                   string
	}
	ui.DynamicOn(func() rowState {
		a.sidebarUI.updates().Get()
		// A split leaf changes this row's marker without a new selection.
		a.paneRevision().Get()
		state := rowState{
			editing: a.sidebarUI.renameID == session.ID, selected: a.sessionID == session.ID,
			inPane: a.sessionInPane(session.ID),
		}
		if state.editing {
			state.failure = a.sidebarUI.renameError
		}
		return state
	}, func(state rowState) {
		a.renderSessionRow(session, state.editing, state.selected, state.inPane, state.failure)
	})
}

func (a *App) renderSessionRow(session contracts.Session, renameActive, selected, inPane bool, failure string) {
	c := ui.Current()
	settings := a.state.Settings
	renameError := renameActive && failure != ""
	rowHeight := design.Sidebar().RowHeight
	var row ui.Element
	if renameActive {
		rowHeight += max(0, design.TextSize(design.TextBase)-design.TextBase) * 1.5
		if renameError {
			rowHeight += design.TextSize(design.TextSmall)*1.5 + 4
		}
		// Button roles are leaves in the accessibility tree. The editor and
		// its error therefore need a neutral row container while editing so
		// keyboard and screen-reader users can reach them.
		row = styleSidebarRow(ui.Row(), session.Title, selected).
			Style(s.Height(rowHeight))
	} else {
		row = controlSidebarConversationRow(session.Title, sidebarConversationStyle{
			Selected: selected,
		})
	}
	row.Key("sidebar-session:" + session.ID)
	hovered := ui.NewSignal(false)
	renaming := renameActive

	if !renaming {
		doubleClick := false
		row.ObserveInput(func(event ui.InputEvent) {
			if event.Kind == ui.InputPointerDown && event.Button == 0 {
				doubleClick = event.Clicks == 2
			}
			if event.Canceled || event.Kind == ui.InputKeyDown {
				doubleClick = false
			}
		})
		row.OnClick(func() {
			if doubleClick {
				doubleClick = false
				a.startSidebarRename(session.ID)
				return
			}
			a.navigate("chat/" + session.ID)
		})
	}
	row.ContextMenu(func(menu *ui.Menu) {
		if !renameActive {
			menu.Item(tr("Rename")).Icon(sidebarSessionMenuIcons["pen"]).OnClick(func() { a.startSidebarRename(session.ID) })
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
				if session.GroupID != "" {
					menu.Item(tr("Remove from group")).Icon(sidebarSessionMenuIcons["minus"]).OnClick(func() { a.assignSidebarSessionGroup(session.ID, "") })
				}
			}).Icon(sidebarSessionMenuIcons["folder"])
		}
		menu.Separator()
		if a.canBranchSession(session) {
			if a.canBranchSessionWorktree(session) {
				menu.Submenu(tr("Branch chat"), func(menu *ui.Menu) {
					menu.Item(tr("Branch chat")).Icon(sidebarSessionMenuIcons["laptop"]).OnClick(func() {
						a.branchSession(session, false)
					})
					menu.Item(tr("Branch chat in a new worktree")).Icon(sidebarSessionMenuIcons["worktree"]).OnClick(func() {
						a.branchSession(session, true)
					})
				}).Icon(sidebarSessionMenuIcons["git-branch"])
			} else {
				menu.Item(tr("Branch chat")).Icon(sidebarSessionMenuIcons["git-branch"]).OnClick(func() { a.branchSession(session, false) })
			}
		}
		menu.Submenu(tr("Copy"), func(menu *ui.Menu) {
			services := c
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
			if session.Branch != "" {
				menu.Item(tr("Copy branch")).Icon(sidebarSessionMenuIcons["git-branch"]).OnClick(func() { services.WriteClipboard(session.Branch) })
			}
		}).Icon(sidebarSessionMenuIcons["copy"])
		menu.Separator()
		menu.Item(tr("Archive")).Icon(sidebarSessionMenuIcons["archive-minimalistic"]).OnClick(func() {
			a.archiveSidebarSession(session.ID)
		})
		menu.Separator()
		menu.Item(tr("Delete")).Icon(sidebarSessionMenuIcons["trash-bin-minimalistic"]).OnClick(func() {
			a.sidebarUI.deleteID = session.ID
			a.sidebarUI.dialogs().deleteSession.Set(true)
		})
	})
	team, hasTeam := a.teamForSession(session.ID)
	if hasTeam {
		row.Label(session.Title + ", " + tr("Team") + ": " + tr(teamStatusLabel(team.Status)))
	}
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(rowHeight), s.Gap(8), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(design.Sidebar().ConversationLeadingWidth), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if hasTeam {
					a.sidebarTeamStatus(team)
				} else if foldedActivity(session) != sidebarActivityNone || session.Unread {
					a.sidebarStatusGlyph(session)
				}
			})
			if renaming {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					title := ui.NewSignal(a.sidebarUI.renameTitle)
					input := ui.TextInputBase(title).OnChange(func() { a.sidebarUI.renameTitle = title.Peek() }).OnSubmit(a.commitSidebarRename)
					input.Label(tr("Session name")).Style(s.Width(s.Fill), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase))).OnShortcut(0, ui.KeyEscape, func() { a.cancelSidebarRename(session.ID) })
					if a.sidebarUI.focusRename {
						input.AutoFocus()
						input.SetTextSelection(0, len([]rune(a.sidebarUI.renameTitle)))
						a.sidebarUI.focusRename = false
						row.ScrollIntoView(ui.ScrollIntoViewOptions{})
					}
					if renameError {
						message := tr("Rename failed")
						ui.Row().Key("sidebar-rename-error:"+session.ID).Role(ui.RoleAlert).Label(message).Description(a.sidebarUI.renameError).Style(s.Width(s.Fill), s.MinWidth(0)).Children(func() {
							ui.Text(message).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Danger))).Tooltip(a.sidebarUI.renameError)
						})
					}
				})
			} else {
				ui.Text(session.Title).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500))
				// A conversation that already sits in a split leaf says so with
				// a split mark beside its name; the row stays a normal row, not
				// a disabled one, because pressing it still focuses that leaf
				// (section 5).
				if inPane {
					ui.Box().Key("sidebar-split-mark:"+session.ID).Label(tr("Open in a split conversation")+" "+session.Title).Style(s.NoShrink(true), s.TextColor(a.palette.Muted)).Children(func() {
						icon("pane-split", 13)
					})
				}
				// The row itself keeps the list's own reorder gesture; the
				// split grip beside the name is what drags a conversation out
				// into a leaf, and pressing it opens the conversation beside
				// this one without a drag at all (section 7).
				a.sidebarSessionGrip(session, hovered)
				ui.DynamicOn(hovered.Get, func(in bool) { a.sidebarSessionCorner(session, in) })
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
	preview := ui.NewSignal(false)
	var cancel func()
	row.OnHover(func(in bool) {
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
	ui.Show(preview.Get, func() {
		ui.AttachTo(row, ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: 6}, func(tip ui.Element) {
			tip.PassThrough(true).Role(ui.RoleTooltip)
			controlSidebarHoverCard(session.Title, infos)
		})
	})
}

// sidebarSessionGrip drags one sidebar conversation into the workspace: released
// over an edge band it opens that conversation beside the leaf, released in the
// middle it arrives as a reference. A click opens it beside the active
// conversation, so a pointer is never the only way in.
func (a *App) sidebarSessionGrip(session contracts.Session, hovered *ui.Signal[bool]) {
	label := tr("Open conversation in a split")
	if session.Title != "" {
		label += " " + session.Title
	}
	grip := ui.Box().Key("sidebar-session-grip:"+session.ID).Label(label).
		Role(ui.RoleButton).Focusable().Style(
		s.Width(design.Controls().IconButtonSize), s.Height(design.Controls().IconButtonSize), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.TextColor(a.palette.Muted), s.Cursor(s.CursorGrab),
	)
	grip.Hidden(func() bool { return !hovered.Get() && !a.paneDrop().Active })
	grip.OnClick(func() { a.openSessionBeside(session.ID) })
	grip.DragFrom(func() any {
		pane, _ := a.paneSessionLeaf(session.ID)
		return paneDrag{kind: worklayout.PayloadSession, pane: pane, session: session.ID, label: session.Title}
	})
	grip.OnDragging(func(held bool) { a.paneDragHeld(held, false) })
	grip.OnDragMissed(func(ui.Point) { a.clearPaneDrop() })
	grip.Children(func() { icon("drag-handle", design.WorkspacePaneGripSize) })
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
