package desktop

import (
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
)

func (a *App) prepareSidebarList(rows []sidebarRow) {
	cursor := a.sidebarUI.selection
	stale := cursor >= len(rows) || (cursor >= 0 && rows[cursor].Session.ID != a.sessionID)
	if !a.sidebarUI.initialized || a.sidebarUI.selectedSession != a.sessionID || stale {
		a.sidebarUI.selection = -1
		for i, row := range rows {
			if row.Session.ID == a.sessionID && a.sessionID != "" {
				a.sidebarUI.selection = i
				break
			}
		}
		a.sidebarUI.selectedSession = a.sessionID
		a.sidebarUI.initialized = true
	}
	a.sidebarList.Selected = &a.sidebarUI.selection
	a.sidebarList.Header = func(i int) bool { return a.sidebarHeaderText(rows[i]) != "" || rows[i].More || rows[i].Empty }
	a.sidebarList.NonStickyHeaders = true
	a.sidebarList.Key = func(i int) any { return "sidebar-list-row:" + rows[i].Key }
	a.sidebarList.Label = func(i int) string {
		if rows[i].Empty {
			return a.sidebarEmptyText(rows[i])
		}
		if rows[i].Header != "" {
			return a.sidebarHeaderText(rows[i])
		}
		return rows[i].Session.Title
	}
	a.sidebarList.Reorder = func(from []int, to int) { a.reorderSidebarRows(rows, from, to) }
	if a.sidebarUI.revealID != "" {
		for i, row := range rows {
			if row.Session.ID == a.sidebarUI.revealID && row.Group == a.sidebarUI.revealGroup {
				a.sidebarList.ScrollIntoView(i)
				a.sidebarUI.revealID = ""
				a.sidebarUI.revealGroup = ""
				break
			}
		}
	}
	if request := a.sidebarUI.revealProject; request != nil {
		for _, project := range a.state.Projects {
			if contracts.SameProjectPath(project.Path, request.Path) && project.DeviceID == request.DeviceID {
				for i, row := range rows {
					if row.Project && row.ProjectID == project.ID {
						a.sidebarList.ScrollIntoView(i)
						a.sidebarUI.revealProject = nil
						break
					}
				}
				break
			}
		}
	}
}

func (a *App) selectedSidebarSession(rows []sidebarRow) string {
	i := a.sidebarUI.selection
	if i >= 0 && i < len(rows) && rows[i].Header == "" && !rows[i].More && !rows[i].Empty {
		return rows[i].Session.ID
	}
	return ""
}

func (a *App) openSidebarSelection(rows []sidebarRow) {
	if id := a.selectedSidebarSession(rows); id != "" && id != a.sessionID {
		a.navigate("chat/" + id)
		a.sidebarUI.focusList = true
	}
}

func (a *App) sidebarHeader(row sidebarRow, index int) {
	closed := a.expanded[row.Key]
	timeline := strings.HasPrefix(row.Key, "timeline:")
	above, below := float32(0), float32(0)
	if index > 0 {
		above = 10
	}
	if !closed && !timeline {
		below = 2
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if row.SessionGroup && a.sidebarUI.renameID == "group:"+row.GroupID {
		rowHeight := design.Sidebar().HeaderHeight
		if a.sidebarUI.renameError != "" {
			rowHeight += design.TextSize(design.TextSmall)*1.5 + 4
		}
		// TODO(mygo 1.0): .Height(rowHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		editor := styleSidebarRow(ui.Row(), a.sidebarHeaderText(row), false).
			Style(s.Margin(above, 0, below, 0), s.Height(rowHeight))
		editor.Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep a.sidebarUI.renameTitle in a *ui.Signal and pass it
				input := ui.TextInputBase(&a.sidebarUI.renameTitle).OnSubmit(a.commitSidebarRename).Label(tr("Group name")).Style(s.Width(s.Fill), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase))).OnShortcut(0, ui.KeyEscape, func() { a.cancelSidebarRename("group:" + row.GroupID) })
				if a.sidebarUI.focusRename {
					// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
					input.Focus().SetTextSelection(0, len([]rune(a.sidebarUI.renameTitle)))
					a.sidebarUI.focusRename = false
					// TODO(mygo 1.0): .ScrollIntoView takes ui.ScrollIntoViewOptions{Align: …} in 1.0 (zero: as little as shows it) and returns nothing
					editor.ScrollIntoView()
				}
				if a.sidebarUI.renameError != "" {
					message := tr("Rename failed")
					ui.Row().Key("sidebar-group-rename-error:"+row.GroupID).Role(ui.RoleAlert).Label(message).Description(a.sidebarUI.renameError).Style(s.Width(s.Fill), s.MinWidth(0)).Children(func() {
						// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(message).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Danger))).Tooltip(a.sidebarUI.renameError)
					})
				}
			})
		})
		return
	}
	// TODO(mygo 1.0): controlSidebarHeading no longer takes a context: give the key to the element it makes with .Key
	heading := controlSidebarHeading(a.sidebarHeaderText(row)).Style(s.Width(s.Fill), s.Margin(above, 0, below, 0)).OnClick(func() {
		a.expanded[row.Key] = !a.expanded[row.Key]
	})
	if row.SessionGroup {
		heading.ContextMenu(func(menu *ui.Menu) {
			menu.Item(tr("Rename")).OnClick(func() {
				a.startSidebarGroupRename(row.GroupID)
			})
			menu.Item(tr("Delete")).OnClick(func() {
				a.dispatch(contracts.Command{Kind: "group.delete", ID: row.GroupID})
			})
		})
	}
	heading.Children(func() {
		if row.ProjectID != "" && a.state.Settings.ShowIcons {
			icon("folder", 13)
		}
		ui.Text(a.sidebarHeaderText(row)).Style(s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if closed && !timeline {
			// TODO(mygo 1.0): .Background(a.palette.Hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(fmt.Sprint(row.Count)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.Font("Geist Mono"), s.Padding(0, 4), s.Radius(4), s.Background(a.palette.Hover))
		}
		ui.Spacer()
		if timeline {
			return
		}
		glyph := "alt-arrow-down"
		if closed {
			glyph = "alt-arrow-right"
		}
		icon(glyph, 12)
	})
}
