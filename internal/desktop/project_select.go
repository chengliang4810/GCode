package desktop

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type projectSelectState struct {
	query    string
	cursor   int
	keyboard bool
	list     ui.ListState
}

func (a *App) toggleProjectMenu() {
	a.projectMenu = !a.projectMenu
	if a.projectMenu {
		a.projectSelect = projectSelectState{}
		for i, p := range a.state.Projects {
			if p.ID == a.projectID {
				a.projectSelect.cursor = i
				a.projectSelect.list.ScrollIntoView(i)
				break
			}
		}
	}
}

func (a *App) projectSelectRows() []contracts.Project {
	query := strings.ToLower(strings.TrimSpace(a.projectSelect.query))
	var rows []contracts.Project
	for _, p := range a.state.Projects {
		if query == "" || strings.Contains(strings.ToLower(p.Name), query) {
			rows = append(rows, p)
		}
	}
	return rows
}

func (a *App) clearProjectSelectSearch() {
	a.projectSelect.query = ""
	a.projectSelect.cursor, a.projectSelect.keyboard = 0, false
	a.projectSelect.list.ScrollIntoView(0)
}

func (a *App) selectComposerProject(p contracts.Project) {
	a.projectID, a.deviceID, a.branch = p.ID, p.DeviceID, p.Branch
	a.projectMenu, a.branchMenu, a.deviceMenu = false, false, false
	a.bottom.ProjectID = p.ID
	a.syncChatWorkspace()
	a.syncComposerFooterGit()
	a.restoreModelSelection()
	a.normalizeReasoning()
}

func (a *App) projectSelectKey(key ui.Key) bool {
	p := &a.projectSelect
	rows := a.projectSelectRows()
	switch key {
	case ui.KeyUp, ui.KeyDown:
		if len(rows) > 0 {
			delta := 1
			if key == ui.KeyUp {
				delta = -1
			}
			p.cursor = (p.cursor + delta + len(rows)) % len(rows)
			p.keyboard = true
			p.list.ScrollIntoView(p.cursor)
		}
		return true
	case ui.KeyEnter:
		if len(rows) > 0 {
			a.selectComposerProject(rows[max(0, min(p.cursor, len(rows)-1))])
		}
		return true
	}
	return false
}

func (a *App) projectPopover(anchor ui.Element) {
	c := ui.Current()
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.projectMenu in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &a.projectMenu, func(panel ui.Element) {
		panel.Key("composer-project-menu")
		s := design.Controls()
		budget, below := composerMenuPlacement(panel, anchor, false, false)
		if below {
			// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .AttachTo is not in 1.0: see docs/ui/migration.md
			panel.AttachTo(anchor, style.AnchorBottomStart, style.AnchorTopStart).Margin(6, 0, 0, 0)
		} else {
			// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
			panel.AttachTo(anchor, style.AnchorTopStart, style.AnchorBottomStart).Margin(0, 0, 6, 0)
		}
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width, _ := c.Size()
		// Preserve the target group's left edge, shrinking the card near the
		// window's right edge instead of shifting it away from the selector.
		availableWidth := max(float32(0), width-16)
		if bounds := anchor.Bounds(); bounds.W > 0 {
			availableWidth = max(float32(0), width-bounds.X-8)
		}
		rowHeight := max(s.NavigationHeight, design.TextSize(s.FontSize)*1.5+s.ButtonPaddingY*2)
		searchHeight := max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)
		actions := 1
		if a.projectID != "" {
			actions++
		}
		fixedHeight := searchHeight + rowHeight*float32(actions) + s.PopupPadding*6 + s.BorderWidth*4
		rows := a.projectSelectRows()
		visibleRows := min(5, max(1, len(rows)), max(0, int((budget-fixedHeight)/rowHeight)))
		listHeight := float32(visibleRows) * rowHeight
		designsystem.SelectPopup(panel).Width(min(float32(320), availableWidth)).
			MaxHeight(budget).SnapToWindow(8).Clip().Label(tr("Select project"))
		a.floatingSurface(panel, s.PopupRadius)
		// TODO(mygo 1.0): controlMenuSearch no longer takes a context: give the key to the element it makes with .Key
		controlMenuSearch(&a.projectSelect.query, tr("Search projects")).
			AutoFocus().OnChange(func() {
			a.projectSelect.cursor, a.projectSelect.keyboard = 0, false
			a.projectSelect.list.ScrollIntoView(0)
		}).OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEscape && k.Text() != "" {
				k.SetText("")
				a.clearProjectSelectSearch()
				return true
			}
			a.projectSelect.query = k.Text()
			return a.projectSelectKey(k.Key)
		})
		controlMenuDivider()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(rows) == 0 {
			emptyLabel := "No results"
			if len(a.state.Projects) == 0 {
				emptyLabel = "No projects added"
			}
			// TODO(mygo 1.0): .Height(listHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Key("composer-project-empty").Style(style.Width(style.Fill), style.Height(listHeight), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(tr(emptyLabel)).Style(style.TextColor(style.Palette.TextMuted))
			})
		} else {
			p := &a.projectSelect
			p.cursor = max(0, min(p.cursor, len(rows)-1))
			p.list.Key = func(i int) any { return rows[i].ID }
			p.list.Label = func(i int) string { return rows[i].Name }
			// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
			// TODO(mygo 1.0): .Height(listHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.List(&p.list, len(rows), func(i int) {
				project := rows[i]
				// TODO(mygo 1.0): controlProjectMenuRow no longer takes a context: give the key to the element it makes with .Key
				controlProjectMenuRow(project.Name, "folder",
					a.projectID == project.ID, p.keyboard && p.cursor == i).
					OnClick(func() { a.selectComposerProject(project) })
			}).Key("composer-project-list").
				Style(style.Width(style.Fill), style.Height(listHeight), style.MinHeight(0)).Focusable().
				OnShortcut(0, ui.KeyUp, func() { a.projectSelectKey(ui.KeyUp) }).
				OnShortcut(0, ui.KeyDown, func() { a.projectSelectKey(ui.KeyDown) }).
				OnShortcut(0, ui.KeyEnter, func() { a.projectSelectKey(ui.KeyEnter) })
		}
		controlMenuDivider()
		// TODO(mygo 1.0): controlProjectMenuRow no longer takes a context: give the key to the element it makes with .Key
		controlProjectMenuRow(tr("New project…"), "plus", false, false).
			Style(style.NoShrink(true)).OnClick(func() { a.projectMenu = false; a.openNewProject() })
		if a.projectID != "" {
			// TODO(mygo 1.0): controlProjectMenuRow no longer takes a context: give the key to the element it makes with .Key
			controlProjectMenuRow(tr("Don't work in a project"), "close",
				false, false).Style(style.NoShrink(true)).OnClick(a.clearComposerProject)
		}
	}).Key("composer-project-menu")

}
