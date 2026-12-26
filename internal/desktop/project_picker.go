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

func (a *App) projectDialogSignal() *ui.Signal[bool] {
	if a.projectOpen == nil {
		a.projectOpen = ui.NewSignal(false)
	}
	return a.projectOpen
}

func (a *App) updateProjectPicker() {
	if a.projectPickerRevision != nil {
		a.projectPickerRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (a *App) openNewProject() {
	a.stopProjectBrowse()
	a.newProject = newProjectState{generation: a.newProject.generation + 1}
	a.projectDialogSignal().Set(true)
	a.paletteVisibility().Set(false)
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
	defer a.updateProjectPicker()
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
	defer a.updateProjectPicker()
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
		if a.closed || ctx.Err() != nil || !a.projectDialogSignal().Peek() || a.newProject.generation != generation {
			return
		}
		defer a.updateProjectPicker()
		p.loading = false
		if err != nil {
			p.error = a.serviceError(err)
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
			finish(result, err)
		})
	}()
}
func (a *App) projectBrowse(folder string) {
	defer a.updateProjectPicker()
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
		if a.closed || ctx.Err() != nil || !a.projectDialogSignal().Peek() || a.newProject.generation != generation {
			return
		}
		defer a.updateProjectPicker()
		p.loading = false
		if err != nil {
			p.error = a.serviceError(err)
		} else {
			p.listing = result
			p.typedPath = result.Path
		}
	}
	if a.win == nil {
		result, err := service.ListDirectories(ctx, request)
		finish(result, err)
		return
	}
	win := a.win
	go func() {
		result, err := service.ListDirectories(ctx, request)
		if ctx.Err() != nil {
			return
		}
		win.Update(func() {
			finish(result, err)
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
	defer a.updateProjectPicker()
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
		if a.closed || ctx.Err() != nil || !a.projectDialogSignal().Peek() || a.newProject.generation != generation {
			return
		}
		defer a.updateProjectPicker()
		p.folderBusy = false
		if err != nil {
			p.error = a.serviceError(err)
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
		finish(result, err)
		return
	}
	win := a.win
	go func() {
		result, err := creator.CreateDirectory(ctx, request)
		if ctx.Err() != nil {
			return
		}
		win.Update(func() {
			finish(result, err)
		})
	}()
}

func (a *App) addPickedProject() {
	defer a.updateProjectPicker()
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
	a.dispatch(contracts.CreateProject{ID: p.submissionID, ProjectCreate: &request})
}
func (a *App) projectCommandFinished(operation contracts.Operation, err error) bool {
	defer a.updateProjectPicker()
	command, ok := operation.(contracts.CreateProject)
	if !ok || command.ProjectCreate == nil {
		return false
	}
	p := &a.newProject
	if p.submission == nil || p.submissionID != command.ID || *p.submission != *command.ProjectCreate {
		return true
	}
	p.submission = nil
	if err != nil {
		p.error = a.serviceError(err)
	} else {
		a.projectDialogSignal().Set(false)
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
		// The created project is an explicit destination: a canvas target
		// remembered for the project being left must not pull the window back
		// while the new project opens its canvas (see selectComposerProject).
		a.canvasTarget = nil
		// The project being left keeps the tree it shows: write it while its
		// active leaf still holds its conversation, because navigating to the
		// canvas below replaces that conversation with the canvas (section 9).
		a.savePaneLayout()
		// A command reply can precede the snapshot carrying the project's ID.
		// Leave existing conversations intact and target the new-chat canvas.
		a.navigate("chat")
		// The new project has no layout yet, so it opens on the
		// new-conversation canvas. The left project was already written
		// above, so the canvas the navigation settled in its active leaf is
		// not saved over the tree it showed.
		a.deviceID, a.branch = project.DeviceID, project.Branch
		a.switchPaneLayoutSaved(project.ID, true, true)
		a.projectMenuSignal().Set(false)
		a.deviceMenuSignal().Set(false)
		a.branchMenu = false
		a.syncChatWorkspace()
		return
	}
}
func (a *App) projectPickerBack() {
	defer a.updateProjectPicker()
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
	open := a.projectDialogSignal()
	if a.projectPickerRevision == nil {
		a.projectPickerRevision = ui.NewSignal(uint64(0))
	}
	ui.Watch(open.Get, func(shown, previous bool) {
		if previous && !shown {
			a.stopProjectBrowse()
		}
	})
	p := &a.newProject
	ui.DialogBase(open, func(back, panel ui.Element) {
		viewport := c.Size()
		maxResults := func() float32 { return max(100, min(360, viewport.Get().Height-180)) }
		back.Style(s.Background(paletteScrim(a.palette.Dark)), s.Justify(s.Start), s.Dynamic(func() s.Attr {
			return s.Padding(max(54, (viewport.Get().Height-maxResults()-120)/2), 0, 0)
		}))
		panel.Label(tr("New project picker")).Style(s.Width(func() float32 {
			return min(560, max(1, viewport.Get().Width-32))
		}), s.Radius(16), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Raised), s.Overflow(s.Clip))
		ui.DynamicOn(a.projectPickerRevision.Get, func(uint64) {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				placeholder := "Search devices…"
				switch p.step {
				case 1:
					placeholder = "Search locations…"
				case 2:
					placeholder = "Search folders…"
				}
				var input *ui.TextInputElement
				queryChanged := ui.NewSignal(uint64(0))
				designsystem.SearchHeader(a.palette.Border, a.palette.Muted, func() {
					input = designsystem.SearchInput(&p.query).Placeholder(tr(placeholder)).OnChange(func() {
						p.selected = 0
						queryChanged.Update(func(n uint64) uint64 { return n + 1 })
						if strings.HasSuffix(p.query, "/") {
							for _, directory := range p.listing.Entries {
								if strings.EqualFold(directory.Name, strings.TrimSuffix(p.query, "/")) {
									a.projectBrowse(directory.Path)
									break
								}
							}
						}
					})
					input.Label(tr("New project search")).AutoFocus()
				})
				ui.Row().Style(s.Height(38), s.Padding(4, 10), s.Gap(2), s.Align(s.Center), s.BorderColor(a.palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					compactTextButton(tr("New project")).OnClick(func() {
						a.stopProjectBrowse()
						p.step = 0
						p.deviceID = ""
						p.query = ""
						p.selected = 0
						p.error = ""
						a.updateProjectPicker()
					})
					if p.deviceID != "" {
						icon("alt-arrow-right", 12)
						deviceName := a.deviceNameFor(p.deviceID)
						compactTextButton(deviceName).Style(s.MinWidth(0), s.MaxWidth(s.Percent(40))).Tooltip(deviceName).OnClick(func() {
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
					if p.step == 2 {
						icon("alt-arrow-right", 12)
						if p.pathEdit {
							projectPickerText(&p.typedPath).OnSubmit(func() { a.projectBrowse(p.typedPath) }).Key("project-path-input").Label(tr("Project path")).AutoFocus().Style(s.MinWidth(0), s.Grow(1)).OnShortcut(0, ui.KeyEscape, func() { p.pathEdit = false; a.updateProjectPicker() })
						} else {
							ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.MinWidth(0)).Children(func() {
								ui.Row().Style(s.Gap(2)).Children(func() { a.projectCrumbs() })
							})
						}
						inlineIconButton("pen", tr("Edit path")).Key("project-edit-path").OnClick(func() { p.pathEdit = !p.pathEdit; p.typedPath = p.listing.Path; a.updateProjectPicker() })
					}
				})
				if p.step == 2 && p.folderForm {
					// Cancelling drops the draft name, exactly like reopening the form.
					closeFolderForm := func() { p.folderForm, p.folderName = false, ""; a.updateProjectPicker() }
					ui.Row().Style(s.Height(44), s.Padding(8, 16), s.Gap(8), s.Align(s.Center), s.BorderColor(a.palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
						name := ui.NewSignal(p.folderName)
						ui.TextInputBase(name).OnChange(func() { p.folderName = name.Peek() }).Placeholder(tr("Folder name")).
							OnSubmit(a.createProjectFolder).Key("project-folder-name").Label(tr("Folder name")).AutoFocus().Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase))).
							OnShortcut(0, ui.KeyEscape, closeFolderForm)
						textButton(tr("Create folder")).Key("project-folder-create").Disabled(func() bool { return p.folderBusy || strings.TrimSpace(name.Get()) == "" }).OnClick(a.createProjectFolder)
						textButton(tr("Cancel")).Key("project-folder-cancel").Disabled(p.folderBusy).OnClick(closeFolderForm)
					})
				}
				readRows := func() []projectPickerRow { queryChanged.Get(); return a.projectPickerRows() }
				var list *ui.ListElement[projectPickerRow, string]
				selected := ui.NewSignal(p.selected)
				move := func(delta int) {
					if n := len(readRows()); n > 0 && list != nil {
						p.selected = (p.selected + delta + n) % n
						selected.Set(p.selected)
						list.ScrollTo(p.selected, s.Center)
					}
				}
				input.OnTextKey(func(key ui.TextKey) bool {
					if key.Key != ui.KeyTab || key.Mods != 0 {
						return false
					}
					rows := readRows()
					if p.selected >= 0 && p.selected < len(rows) {
						key.SetText(rows[p.selected].title)
						return true
					}
					return false
				})
				input.OnSubmit(func() {
					rows := readRows()
					if p.selected >= 0 && p.selected < len(rows) {
						a.chooseProjectPicker(rows[p.selected])
					}
				})
				input.OnKey(func(event ui.KeyEvent) bool {
					switch {
					case event.Mods == 0 && event.Key == ui.KeyDown:
						move(1)
					case event.Mods == 0 && event.Key == ui.KeyUp:
						move(-1)
					case event.Mods == 0 && (event.Key == ui.KeyLeft || event.Key == ui.KeyBackspace) && p.query == "":
						a.projectPickerBack()
					case event.Mods == ui.Ctrl && event.Key == ui.KeyL && p.step == 2:
						p.pathEdit = true
						a.updateProjectPicker()
					case event.Mods == ui.Cmd && event.Key == ui.KeyEnter:
						a.addPickedProject()
					default:
						return false
					}
					return true
				})
				ui.Watch(queryChanged.Get, func(_, _ uint64) { selected.Set(p.selected) })
				showRows := func() bool { return len(readRows()) > 0 && !p.loading && p.error == "" }
				ui.Show(showRows, func() {
					list = ui.List(readRows, func(row projectPickerRow) string { return row.key }, func(row projectPickerRow, r ui.ListRow) {
						ui.Column().Style(s.Width(s.Fill), s.Padding(0, 8)).Children(func() {
							button := designsystem.ResultRow(designsystem.ProjectPickerResultRow, 0, func() bool { return selected.Get() == r.Index() }, paletteSelection(a.palette.Dark), a.palette.Hover).
								Key("project-picker-row:" + row.key).Label(tr("Project folder: ") + tr(row.title)).
								OnClick(func() { a.chooseProjectPicker(row) }).OnHover(func(in bool) {
								if in {
									p.selected = r.Index()
									selected.Set(p.selected)
								}
							})
							button.Children(func() {
								ui.Icon(assets.Icon(row.glyph)).Style(s.Width(16), s.Height(16), s.TextColor(a.palette.Muted))
								paletteHighlight(row.title, p.query, a.palette.Accent).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.FontSize(design.TextSize(design.TextBase)))
								if row.device != nil {
									color := a.palette.Faint
									if deviceOnline(*row.device) {
										color = a.palette.Success
									}
									ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(color))
								}
								if row.directory != nil && row.directory.Project {
									icon("git-branch", 14)
								}
							})
						})
					})
					list.Label(tr("Project folders")).Style(s.Height(func() float32 { return min(maxResults(), float32(len(readRows()))*32+16) }), s.Padding(8, 0), s.Gap(2), s.Width(s.Fill))
				}, func() {
					ui.Column().Style(s.Padding(24, 16), s.Gap(6)).Children(func() {
						if p.loading {
							if p.step == 1 {
								ui.Text(tr("Loading locations…"))
							} else {
								ui.Text(tr("Loading folders…"))
							}
						} else if p.error != "" {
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
							ui.Text(hint).Style(s.TextColor(a.palette.Muted))
						}
					})
				})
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
							textButton(tr("New folder")).Key("project-new-folder").Disabled(p.loading || p.error != "" || p.folderBusy || p.listing.Path == "").OnClick(func() {
								p.folderForm = !p.folderForm
								p.folderName = ""
								a.updateProjectPicker()
							})
						}
						textButton(tr("Add project")).Key("project-add-confirm").Disabled(p.loading || p.error != "" || p.submission != nil || p.listing.Path == "").OnClick(a.addPickedProject)
					}
				})
			})
		})
	})
}

func projectPickerText(value *string) *ui.TextInputElement {
	text := ui.NewSignal(*value)
	return ui.TextInputBase(text).OnChange(func() { *value = text.Peek() })
}
