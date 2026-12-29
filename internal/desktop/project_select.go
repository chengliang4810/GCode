package desktop

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type projectSelectState struct {
	query  string
	cursor int
}

func (a *App) deviceMenuSignal() *ui.Signal[bool] {
	if a.deviceMenu == nil {
		a.deviceMenu = ui.NewSignal(false)
	}
	return a.deviceMenu
}

func (a *App) projectMenuSignal() *ui.Signal[bool] {
	if a.projectMenu == nil {
		a.projectMenu = ui.NewSignal(false)
	}
	return a.projectMenu
}

func (a *App) toggleProjectMenu() {
	open := a.projectMenuSignal()
	if open.Peek() {
		open.Set(false)
		return
	}
	a.projectSelect = projectSelectState{}
	for i, project := range a.state.Projects {
		if project.ID == a.projectID {
			a.projectSelect.cursor = i
			break
		}
	}
	open.Set(true)
}

func (a *App) projectSelectRows(text string) []contracts.Project {
	query := strings.ToLower(strings.TrimSpace(text))
	var rows []contracts.Project
	for _, p := range a.state.Projects {
		if query == "" || strings.Contains(strings.ToLower(p.Name), query) {
			rows = append(rows, p)
		}
	}
	return rows
}

func (a *App) selectComposerProject(p contracts.Project) {
	// Switching projects switches the layout with it: the project being
	// left keeps its tree, the one entered restores its own (section 9).
	// The picker names an explicit destination: the canvas target remembered
	// for the project being left must not pull the window back while a layout
	// with no saved tree opens on its canvas.
	if p.ID != a.projectID {
		a.canvasTarget = nil
	}
	a.deviceID, a.branch = p.DeviceID, p.Branch
	// Choosing a project for a new draft must leave the draft on screen.
	a.switchPaneLayout(p.ID, a.sessionID != "")
	a.projectMenuSignal().Set(false)
	a.branchMenu = false
	a.deviceMenuSignal().Set(false)
	a.syncChatWorkspace()
	a.syncComposerFooterGit()
	a.footerGit.refreshRefView()
	a.restoreModelSelection()
	a.normalizeReasoning()
	a.publishTranscriptUpdates()
}

func (a *App) projectPopover(anchor ui.Element) {
	viewport := ui.Current().Size()
	open := a.projectMenuSignal()
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		s := design.Controls()
		width := func() float32 {
			window := viewport.Get()
			return min(320, max(0, window.Width-anchor.Bounds().X-8))
		}
		rowHeight := max(s.NavigationHeight, design.TextSize(s.FontSize)*1.5+s.ButtonPaddingY*2)
		searchHeight := max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)
		actions := 1
		if a.projectID != "" {
			actions++
		}
		fixedHeight := searchHeight + rowHeight*float32(actions) + s.PopupPadding*6 + s.BorderWidth*4
		budget := func() float32 {
			window := viewport.Get()
			bounds := anchor.Bounds()
			above := bounds.Y - 14
			if above >= fixedHeight+rowHeight {
				return min(640, above)
			}
			return min(640, max(0, above, window.Height-bounds.Y-bounds.H-14))
		}
		query := ui.NewSignal(a.projectSelect.query)
		rows := func() []contracts.Project {
			return a.projectSelectRows(query.Get())
		}
		height := func() float32 {
			return float32(min(5, max(1, len(rows())), max(0, int((budget()-fixedHeight)/rowHeight)))) * rowHeight
		}
		cursor := ui.NewSignal(-1)
		var list *ui.ListElement[contracts.Project, string]
		updateQuery := func(value string) {
			a.projectSelect.query = value
			a.projectSelect.cursor = 0
			cursor.Set(-1)
		}
		navigate := func(key ui.Key) bool {
			items := rows()
			switch key {
			case ui.KeyUp, ui.KeyDown:
				if len(items) > 0 {
					delta := 1
					if key == ui.KeyUp {
						delta = -1
					}
					i := (a.projectSelect.cursor + delta + len(items)) % len(items)
					a.projectSelect.cursor = i
					cursor.Set(i)
					list.ScrollTo(i, 0)
				}
			case ui.KeyEnter:
				if len(items) > 0 {
					a.selectComposerProject(items[min(a.projectSelect.cursor, len(items)-1)])
				}
			default:
				return false
			}
			return true
		}
		designsystem.SelectPopup(panel, anchor).Key("composer-project-menu").Label(tr("Select project")).
			Style(style.Width(width), style.MaxHeight(budget), style.Overflow(style.Clip))
		a.floatingSurface(panel, s.PopupRadius)
		panel.Children(func() {
			input := controlMenuSearchSignal(query, tr("Search projects"))
			input.AutoFocus()
			input.OnTextKey(func(key ui.TextKey) bool {
				if key.Key == ui.KeyEscape && key.Text() != "" {
					updateQuery("")
					key.SetText("")
					return true
				}
				return navigate(key.Key)
			})
			ui.Watch(query.Get, func(value, previous string) {
				if value != previous || value != a.projectSelect.query {
					updateQuery(value)
					if list != nil {
						list.ScrollTo(0, 0)
					}
				}
			})
			controlMenuDivider()
			ui.Show(func() bool { return len(rows()) == 0 }, func() {
				label := "No results"
				if len(a.state.Projects) == 0 {
					label = "No projects added"
				}
				ui.Box().Key("composer-project-empty").Style(style.Width(style.Fill), style.Height(height),
					style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Text(tr(label)).Style(style.TextColor(style.Palette.TextMuted))
				})
			})
			list = ui.List(rows, func(p contracts.Project) string { return p.ID }, func(p contracts.Project, row ui.ListRow) {
				ui.DynamicOn(func() bool { return cursor.Get() == row.Index() }, func(active bool) {
					controlProjectMenuRow(p.Name, "folder", a.projectID == p.ID, active).Key("composer-project-option:" + p.ID).
						OnClick(func() { a.selectComposerProject(p) })
				})
			}).EstimatedRowHeight(rowHeight).RowLabel(func(p contracts.Project) string { return p.Name })
			list.Key("composer-project-list").Style(style.Width(style.Fill), style.Height(func() float32 {
				if len(rows()) == 0 {
					return 0
				}
				return height()
			}), style.MinHeight(0)).Focusable().OnKey(func(event ui.KeyEvent) bool {
				return event.Mods == 0 && navigate(event.Key)
			})
			list.ScrollTo(a.projectSelect.cursor, 0)
			controlMenuDivider()
			controlProjectMenuRow(tr("New project…"), "plus", false, false).Key("composer-project-new").
				Style(style.NoShrink(true)).OnClick(func() { open.Set(false); a.openNewProject() })
			if a.projectID != "" {
				controlProjectMenuRow(tr("Don't work in a project"), "close", false, false).Key("composer-project-none").
					Style(style.NoShrink(true)).OnClick(a.clearComposerProject)
			}
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 6, EdgeMargin: 8})
}
