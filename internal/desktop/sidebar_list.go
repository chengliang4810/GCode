package desktop

import (
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
)

func (a *App) prepareSidebarList(rows []sidebarRow) (reveal int) {
	reveal = -1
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
	if a.sidebarUI.revealID != "" {
		for i, row := range rows {
			if row.Session.ID == a.sidebarUI.revealID && row.Group == a.sidebarUI.revealGroup {
				reveal = i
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
						reveal = i
						a.sidebarUI.revealProject = nil
						break
					}
				}
				break
			}
		}
	}
	return reveal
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
	if row.SessionGroup && a.sidebarUI.renameID == "group:"+row.GroupID {
		rowHeight := design.Sidebar().HeaderHeight
		if a.sidebarUI.renameError != "" {
			rowHeight += design.TextSize(design.TextSmall)*1.5 + 4
		}
		editor := styleSidebarRow(ui.Row(), a.sidebarHeaderText(row), false).
			Style(s.Margin(above, 0, below, 0), s.Height(rowHeight))
		editor.Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				title := ui.NewSignal(a.sidebarUI.renameTitle)
				input := ui.TextInputBase(title).OnChange(func() { a.sidebarUI.renameTitle = title.Peek() }).OnSubmit(a.commitSidebarRename)
				input.Label(tr("Group name")).Style(s.Width(s.Fill), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase))).OnShortcut(0, ui.KeyEscape, func() { a.cancelSidebarRename("group:" + row.GroupID) })
				if a.sidebarUI.focusRename {
					input.SetTextSelection(0, len([]rune(a.sidebarUI.renameTitle)))
					input.AutoFocus()
					a.sidebarUI.focusRename = false
					editor.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
				if a.sidebarUI.renameError != "" {
					message := tr("Rename failed")
					ui.Row().Key("sidebar-group-rename-error:"+row.GroupID).Role(ui.RoleAlert).Label(message).Description(a.sidebarUI.renameError).Style(s.Width(s.Fill), s.MinWidth(0)).Children(func() {
						ui.Text(message).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Danger))).Tooltip(a.sidebarUI.renameError)
					})
				}
			})
		})
		return
	}
	heading := controlSidebarHeading(a.sidebarHeaderText(row)).Key(row.Key+":toggle").Style(s.Width(s.Fill), s.Margin(above, 0, below, 0)).OnClick(func() {
		a.expanded[row.Key] = !a.expanded[row.Key]
		a.refreshSidebarRows()
	})
	if row.SessionGroup {
		heading.ContextMenu(func(menu *ui.Menu) {
			designsystem.Menu(menu)
			menu.Item(tr("Rename")).OnClick(func() {
				a.startSidebarGroupRename(row.GroupID)
			})
			menu.Item(tr("Delete")).OnClick(func() {
				a.dispatch(contracts.DeleteGroup{ID: row.GroupID})
			})
		})
	}
	heading.Children(func() {
		if row.ProjectID != "" && a.state.Settings.ShowIcons {
			icon("folder", 13)
		}
		ui.Text(a.sidebarHeaderText(row)).Style(s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500))
		if closed && !timeline {
			ui.Text(fmt.Sprint(row.Count)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.Font("Ioskeley Mono"), s.Padding(0, 4), s.Radius(4), s.Background(a.palette.Hover))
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
