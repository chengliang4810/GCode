package desktop

import (
	"context"
	"fmt"
	"path"
	"strings"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type newProjectState struct {
	step                              int // devices, locations, folders
	deviceID, query, typedPath, error string
	// folderName is the draft name of a folder created inside the browsed
	// folder; folderForm shows its input, folderBusy blocks resubmission.
	folderName             string
	pathEdit, loading      bool
	folderForm, folderBusy bool
	locations              contracts.DirectoryLocations
	listing                contracts.DirectoryListing
	selected               int
	list                   ui.ListState
	input                  ui.Handle
	generation             uint64
	cancel                 context.CancelFunc
	submission             *contracts.ProjectCreate
	submissionID           string
	created                *contracts.ProjectCreate
}
type projectPickerRow struct {
	key, title, glyph string
	device            *contracts.Device
	location          *contracts.DirectoryLocation
	directory         *contracts.DirectoryEntry
}

func (a *App) projectCrumbs() {
	p := &a.newProject
	current := p.listing.Path
	if p.loading || p.error != "" {
		current = p.typedPath
	}
	home := p.listing.Home
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if home == "" || !strings.HasPrefix(current, home) {
		ui.Text(current).Label(tr("Project folder trail")).Style(s.SingleLine(true), s.Padding(4, 6), s.FontSize(design.TextSize(design.TextBase)))
		return
	}
	crumb := func(title, folder string) {
		if folder == current {
			ui.Text(title).Label(tr("Project folder trail")).Style(s.SingleLine(true), s.Padding(4, 6), s.FontSize(design.TextSize(design.TextBase)))
		} else {
			compactTextButton(title).OnClick(func() { a.projectBrowse(folder) })
		}
	}
	crumb("Home", home)
	folder := home
	for _, part := range strings.Split(strings.TrimPrefix(current, strings.TrimSuffix(home, "/")+"/"), "/") {
		if part == "" || current == home {
			break
		}
		icon("alt-arrow-right", 12)
		folder = path.Join(folder, part)
		crumb(part, folder)
	}
}

func (a *App) openNewProject() {
	a.stopProjectBrowse()
	a.newProject = newProjectState{generation: a.newProject.generation + 1}
	a.projectOpen = true
	a.paletteOpen = false
	a.stopPaletteSearch()
}
func (a *App) stopProjectBrowse() {
	if a.newProject.cancel != nil {
		a.newProject.cancel()
		a.newProject.cancel = nil
	}
	a.newProject.generation++
	a.newProject.loading = false
	a.newProject.folderBusy = false
}

// chooseProjectDevice opens the location list of one device. Locations are a
// host query, so volumes added or removed while the app runs show up on open.
func (a *App) chooseProjectDevice(deviceID string) {
	a.stopProjectBrowse()
	p := &a.newProject
	p.deviceID = deviceID
	p.step = 1
	p.query = ""
	p.selected = 0
	p.error = ""
	p.locations = contracts.DirectoryLocations{DeviceID: deviceID}
	p.listing = contracts.DirectoryListing{}
	a.listProjectLocations()
}

func (a *App) listProjectLocations() {
	a.stopProjectBrowse()
	p := &a.newProject
	service, ok := a.service.(contracts.ProjectDirectoryService)
	if !ok {
		p.error = "Folder browsing is unavailable"
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	p.cancel = cancel
	p.loading = true
	generation := p.generation
	request := contracts.DirectoryRequest{DeviceID: p.deviceID}
	finish := func(result contracts.DirectoryLocations, err error) {
		if a.closed || ctx.Err() != nil || !a.projectOpen || a.newProject.generation != generation {
			return
		}
		p.loading = false
		if err != nil {
			p.error = err.Error()
			return
		}
		p.locations = result
	}
	if a.win == nil {
		finish(service.ListDirectoryLocations(ctx, request))
		return
	}
	win := a.win
	go func() {
		result, err := service.ListDirectoryLocations(ctx, request)
		if ctx.Err() != nil {
			return
		}
		win.Update(func() {
			// TODO(mygo 1.0): finish reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			finish(err)
		})
	}()
}
func (a *App) projectBrowse(folder string) {
	a.stopProjectBrowse()
	p := &a.newProject
	p.step = 2
	p.query = ""
	p.selected = 0
	p.error = ""
	p.pathEdit = false
	p.folderForm = false
	p.folderName = ""
	if folder != "" {
		p.typedPath = folder
	}
	service, ok := a.service.(contracts.ProjectDirectoryService)
	if !ok {
		p.error = "Folder browsing is unavailable"
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	p.cancel = cancel
	p.loading = true
	generation := p.generation
	request := contracts.DirectoryRequest{DeviceID: p.deviceID, Path: folder}
	finish := func(result contracts.DirectoryListing, err error) {
		if a.closed || ctx.Err() != nil || !a.projectOpen || a.newProject.generation != generation {
			return
		}
		p.loading = false
		if err != nil {
			p.error = err.Error()
		} else {
			p.listing = result
			p.typedPath = result.Path
		}
	}
	if a.win == nil {
		result, err := service.ListDirectories(ctx, request)
		// TODO(mygo 1.0): finish reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		finish(err)
		return
	}
	win := a.win
	go func() {
		result, err := service.ListDirectories(ctx, request)
		if ctx.Err() != nil {
			return
		}
		win.Update(func() {
			// TODO(mygo 1.0): finish reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			finish(err)
		})
	}()
}
func (a *App) projectPickerRows() []projectPickerRow {
	p := &a.newProject
	var rows []projectPickerRow
	switch p.step {
	case 0:
		for _, device := range a.state.Devices {
			if queryWordsMatch(p.query, device.Name) {
				rows = append(rows, projectPickerRow{key: device.ID, title: device.Name, glyph: deviceGlyph(device), device: &device})
			}
		}
	case 1:
		for _, location := range p.locations.Locations {
			if queryWordsMatch(p.query, location.Name) || queryWordsMatch(p.query, location.Path) {
				rows = append(rows, projectPickerRow{key: locationKey(location), title: location.Name, glyph: locationGlyph(location), location: &location})
			}
		}
	case 2:
		for _, directory := range p.listing.Entries {
			if directory.Hidden && !strings.HasPrefix(p.query, ".") {
				continue
			}
			if queryWordsMatch(p.query, directory.Name) {
				rows = append(rows, projectPickerRow{key: directory.Path, title: directory.Name, glyph: "folder", directory: &directory})
			}
		}
	}
	return rows
}
func (p *newProjectState) browseTruncated() bool {
	return (p.step == 1 && p.locations.Truncated) || (p.step == 2 && p.listing.Truncated)
}

func deviceGlyph(device contracts.Device) string {
	if device.Platform == "darwin" {
		return "laptop"
	}
	if device.Platform == "linux" {
		return "remote-server"
	}
	return "monitor"
}
func locationGlyph(location contracts.DirectoryLocation) string {
	switch location.Kind {
	case contracts.LocationHome:
		return "home"
	case contracts.LocationVolume:
		return "hard-drive"
	}
	return "folder"
}

// locationKey keeps one stable automation key per location; the home row keeps
// the long-standing "home" key so existing native flows still find it.
func locationKey(location contracts.DirectoryLocation) string {
	if location.Kind == contracts.LocationHome {
		return "home"
	}
	return "location:" + location.Path
}
func deviceOnline(device contracts.Device) bool {
	return device.Current || device.Status == "online" || device.Status == "connected"
}
func (a *App) chooseProjectPicker(row projectPickerRow) {
	p := &a.newProject
	p.input.Focus()
	if row.device != nil {
		a.chooseProjectDevice(row.device.ID)
		return
	}
	if row.location != nil {
		a.projectBrowse(row.location.Path)
		return
	}
	if row.directory != nil {
		a.projectBrowse(row.directory.Path)
		return
	}
	a.projectBrowse("")
}

// createProjectFolder creates one folder inside the browsed folder on the
// device that owns the files, then enters it so it can be added as a project.
func (a *App) createProjectFolder() {
	p := &a.newProject
	name := strings.TrimSpace(p.folderName)
	if p.step != 2 || p.folderBusy || name == "" || p.listing.Path == "" {
		return
	}
	creator, ok := a.service.(contracts.ProjectDirectoryCreator)
	if !ok {
		p.error = a.t("This device cannot create folders")
		return
	}
	a.stopProjectBrowse()
	p.folderBusy = true
	p.error = ""
	ctx, cancel := context.WithCancel(a.ctx)
	p.cancel = cancel
	generation := p.generation
	request := contracts.DirectoryCreateRequest{DeviceID: p.deviceID, Parent: p.listing.Path, Name: name}
	finish := func(result contracts.DirectoryListing, err error) {
		if a.closed || ctx.Err() != nil || !a.projectOpen || a.newProject.generation != generation {
			return
		}
		p.folderBusy = false
		if err != nil {
			p.error = err.Error()
			return
		}
		p.folderForm = false
		p.folderName = ""
		p.query = ""
		p.selected = 0
		p.listing = result
		p.typedPath = result.Path
	}
	if a.win == nil {
		result, err := creator.CreateDirectory(ctx, request)
		// TODO(mygo 1.0): finish reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		finish(err)
		return
	}
	win := a.win
	go func() {
		result, err := creator.CreateDirectory(ctx, request)
		if ctx.Err() != nil {
			return
		}
		win.Update(func() {
			// TODO(mygo 1.0): finish reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			finish(err)
		})
	}()
}

func (a *App) addPickedProject() {
	p := &a.newProject
	if p.step != 2 || p.loading || p.error != "" || p.listing.Path == "" {
		return
	}
	request := contracts.ProjectCreate{DeviceID: p.deviceID, Name: path.Base(p.listing.Path), Path: p.listing.Path}
	if p.submission != nil {
		return
	}
	p.submission = &request
	p.generation++
	p.submissionID = fmt.Sprintf("project-picker-%d", p.generation)
	a.dispatch(contracts.Command{Kind: "project.create", ID: p.submissionID, ProjectCreate: &request})
}
func (a *App) projectCommandFinished(command contracts.Command, err error) bool {
	if command.Kind != "project.create" || command.ProjectCreate == nil {
		return false
	}
	p := &a.newProject
	if p.submission == nil || p.submissionID != command.ID || *p.submission != *command.ProjectCreate {
		return true
	}
	p.submission = nil
	if err != nil {
		p.error = err.Error()
	} else {
		a.projectOpen = false
		a.stopProjectBrowse()
		a.sidebarUI.projectsClosed = false
		request := *command.ProjectCreate
		a.sidebarUI.revealProject = &request
		p.created = &request
		a.selectCreatedProject()
	}
	return true
}

func (a *App) selectCreatedProject() {
	request := a.newProject.created
	if request == nil {
		return
	}
	for _, project := range a.state.Projects {
		if !contracts.SameProjectPath(project.Path, request.Path) || project.DeviceID != request.DeviceID {
			continue
		}
		a.newProject.created = nil
		// A command reply can precede the snapshot carrying the project's ID.
		// Leave existing conversations intact and target the new-chat canvas.
		a.navigate("chat")
		a.projectID, a.deviceID, a.branch = project.ID, project.DeviceID, project.Branch
		a.projectMenuSignal().Set(false)
		a.deviceMenu, a.branchMenu = false, false
		a.bottom.ProjectID = project.ID
		a.syncChatWorkspace()
		return
	}
}
func (a *App) projectPickerBack() {
	p := &a.newProject
	if p.pathEdit {
		p.pathEdit = false
		return
	}
	switch p.step {
	case 2:
		if p.listing.Path != p.listing.Home && p.listing.Parent != "" && p.listing.Parent != p.listing.Path {
			a.projectBrowse(p.listing.Parent)
			return
		}
		a.stopProjectBrowse()
		p.step = 1
		a.listProjectLocations()
	case 1:
		a.stopProjectBrowse()
		p.step = 0
	}
	p.query = ""
	p.selected = 0
	p.error = ""
	p.folderForm = false
	p.folderName = ""
}
func (a *App) newProjectDialog() {
	c := ui.Current()
	if !a.projectOpen {
		a.stopProjectBrowse()
		return
	}
	p := &a.newProject
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep a.projectOpen in a *ui.Signal and pass it
	ui.DialogBase(&a.projectOpen, func(back, panel ui.Element) {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width, height := c.Size()
		maxResults := max(float32(100), min(float32(360), height-180))
		top := max(float32(54), (height-maxResults-120)/2)
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		back.Background(paletteScrim(a.palette.Dark)).Justify(s.Start).Padding(top, 0, 0)
		// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Label(tr("New project picker")).Width(min(560, width-32)).Radius(16).Border(1, a.palette.Border).Background(a.palette.Raised).Clip()
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			placeholder := "Search devices…"
			switch p.step {
			case 1:
				placeholder = "Search locations…"
			case 2:
				placeholder = "Search folders…"
			}
			var input ui.Element
			designsystem.SearchHeader(a.palette.Border, a.palette.Muted, func() {
				input = designsystem.SearchInput(&p.query).Bind(&p.input).Label(tr("New project search")).Placeholder(tr(placeholder)).AutoFocus().OnChange(func() {
					p.selected = 0
					if strings.HasSuffix(p.query, "/") {
						for _, directory := range p.listing.Entries {
							if strings.EqualFold(directory.Name, strings.TrimSuffix(p.query, "/")) {
								a.projectBrowse(directory.Path)
								break
							}
						}
					}
				})
			})
			// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Height(38), s.Padding(4, 10), s.Gap(2), s.Align(s.Center), s.BorderColor(a.palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				compactTextButton(tr("New project")).OnClick(func() {
					a.stopProjectBrowse()
					p.step = 0
					p.deviceID = ""
					p.query = ""
					p.selected = 0
					p.error = ""
				})
				if p.deviceID != "" {
					icon("alt-arrow-right", 12)
					compactTextButton(a.deviceNameFor(p.deviceID)).OnClick(func() {
						if p.step == 2 {
							a.stopProjectBrowse()
							p.step = 1
							p.query = ""
							p.selected = 0
							p.error = ""
							a.listProjectLocations()
						}
					})
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if p.step == 2 {
					icon("alt-arrow-right", 12)
					if p.pathEdit {
						// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep p.typedPath in a *ui.Signal and pass it
						ui.TextInputBase(&p.typedPath).OnSubmit(func() { a.projectBrowse(p.typedPath) }).Key("project-path-input").Label(tr("Project path")).AutoFocus().Style(s.MinWidth(0), s.Grow(1)).OnShortcut(0, ui.KeyEscape, func() { p.pathEdit = false })
					} else {
						ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.MinWidth(0)).Children(func() {
							ui.Row().Style(s.Gap(2)).Children(func() { a.projectCrumbs() })
						})
					}
					// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
					inlineIconButton("pen", tr("Edit path")).OnClick(func() { p.pathEdit = !p.pathEdit; p.typedPath = p.listing.Path })
				}
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if p.step == 2 && p.folderForm {
				// Cancelling drops the draft name, exactly like reopening the form.
				closeFolderForm := func() { p.folderForm, p.folderName = false, "" }
				// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Height(44), s.Padding(8, 16), s.Gap(8), s.Align(s.Center), s.BorderColor(a.palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep p.folderName in a *ui.Signal and pass it
					ui.TextInputBase(&p.folderName).Placeholder(tr("Folder name")).
						OnSubmit(a.createProjectFolder).Key("project-folder-name").Label(tr("Folder name")).AutoFocus().Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase))).
						OnShortcut(0, ui.KeyEscape, closeFolderForm)
					// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
					textButton(tr("Create folder")).Disabled(p.folderBusy || strings.TrimSpace(p.folderName) == "").OnClick(a.createProjectFolder)
					// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
					textButton(tr("Cancel")).Disabled(p.folderBusy).OnClick(closeFolderForm)
				})
			}
			rows := a.projectPickerRows()
			p.selected = max(0, min(max(0, len(rows)-1), p.selected))
			choose := func() {
				if p.selected < len(rows) {
					a.chooseProjectPicker(rows[p.selected])
				}
			}
			move := func(delta int) {
				if len(rows) > 0 {
					p.selected = (p.selected + delta + len(rows)) % len(rows)
					p.list.ScrollTo(p.selected, s.Center)
				}
			}
			input.OnShortcut(0, ui.KeyDown, func() { move(1) }).OnShortcut(0, ui.KeyUp, func() { move(-1) }).OnShortcut(0, ui.KeyLeft, a.projectPickerBack).OnShortcut(0, ui.KeyBackspace, func() {
				if p.query == "" {
					a.projectPickerBack()
				}
			}).OnShortcut(ui.Ctrl, ui.KeyL, func() {
				if p.step > 0 {
					p.pathEdit = true
				}
			}).OnShortcut(ui.Cmd, ui.KeyEnter, a.addPickedProject).OnSubmit(choose).OnShortcut(0, ui.KeyTab, func() {
				if len(rows) > 0 {
					p.query = rows[p.selected].title
				}
			})
			p.list.Key = func(i int) any { return rows[i].key }
			p.list.Label = func(i int) string { return rows[i].title }
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(rows) > 0 && !p.loading && p.error == "" {
				// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
				// TODO(mygo 1.0): .Height(min(maxResults, float32(len(rows))*32+16)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.List(&p.list, len(rows), func(i int) {
					row := rows[i]
					ui.Column().Style(s.Width(s.Fill), s.Padding(0, 8)).Children(func() {
						// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
						button := designsystem.ResultRow(c.Key("project-picker-row:"+row.key), designsystem.ProjectPickerResultRow, 0, i == p.selected, paletteSelection(a.palette.Dark), a.palette.Hover).
							Label(tr("Project folder: ") + tr(row.title)).OnClick(func() { a.chooseProjectPicker(row) }).HandleInput(func(event ui.InputEvent) bool {
							// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
							if event.Kind == ui.InputPointerMove && event.Button < 0 {
								p.selected = i
								return true
							}
							return false
						})
						button.Children(func() {
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Icon(assets.Icon(row.glyph)).Style(s.Width(16), s.Height(16), s.TextColor(a.palette.Muted))
							paletteHighlight(row.title, p.query, a.palette.Accent).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.FontSize(design.TextSize(design.TextBase)))
							if row.device != nil {
								color := a.palette.Faint
								if deviceOnline(*row.device) {
									color = a.palette.Success
								}
								// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(color))
							}
							if row.directory != nil && row.directory.Project {
								icon("git-branch", 14)
							}
						})
					})
				}).Label(tr("Project folders")).Style(s.Height(min(maxResults, float32(len(rows))*32+16)), s.Padding(8, 0), s.Gap(2), s.Width(s.Fill))
			} else {
				ui.Column().Style(s.Padding(24, 16), s.Gap(6)).Children(func() {
					if p.loading {
						if p.step == 1 {
							ui.Text(tr("Loading locations…"))
						} else {
							ui.Text(tr("Loading folders…"))
						}
					} else if p.error != "" {
						// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(p.error).Style(s.TextColor(a.palette.Readable(a.palette.Danger)))
						textButton(tr("Retry")).OnClick(func() {
							if p.step == 1 {
								a.listProjectLocations()
								return
							}
							a.projectBrowse(p.typedPath)
						})
					} else {
						title, hint := "No folders here", tr("Add this folder with ")+paletteShortcut("Mod+Enter")+tr(", or go back with ←.")
						switch p.step {
						case 0:
							title, hint = "No devices found", "Try another device name."
						case 1:
							title, hint = "No locations found", "Try Home or a drive name."
						case 2:
							if p.query != "" {
								title, hint = "No folders match", "Type a path like ~/code or /mnt to jump there."
							}
						}
						if p.browseTruncated() {
							title = tr("Folder list is incomplete")
							hint = tr("Enter a path to browse directly.")
						}
						ui.Text(title)
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(hint).Style(s.TextColor(a.palette.Muted))
					}
				})
			}
			// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Padding(7, 16), s.Gap(12), s.Align(s.Center), s.BorderColor(a.palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				if !p.loading && p.error == "" && p.browseTruncated() {
					a.paletteKeyHint("↑ ↓", "Partial list")
				} else {
					a.paletteKeyHint("↑ ↓", "Navigate")
				}
				a.paletteKeyHint("↵", "Open")
				ui.Box().Style(s.Grow(1))
				if p.step == 2 {
					if _, ok := a.service.(contracts.ProjectDirectoryCreator); ok {
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("New folder")).Disabled(p.loading || p.error != "" || p.folderBusy || p.listing.Path == "").OnClick(func() {
							p.folderForm = !p.folderForm
							p.folderName = ""
						})
					}
					// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
					textButton(tr("Add project")).Disabled(p.loading || p.error != "" || p.submission != nil || p.listing.Path == "").OnClick(a.addPickedProject)
				}
			})
		})
	})
}
