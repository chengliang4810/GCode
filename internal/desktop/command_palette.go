package desktop

import (
	"context"
	"fmt"
	"path"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/workbench"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type commandPaletteState struct {
	tab                     int
	selected                int
	activeKey               string
	list                    ui.ListState
	input                   ui.Handle
	result                  contracts.WorkspaceSearchResult
	query, projectID, error string
	loading                 bool
	generation              uint64
	cancel                  context.CancelFunc
}
type paletteRow struct {
	key, section, title, subtitle, glyph, command string
	session                                       *contracts.Session
	file                                          *contracts.File
	line, column                                  int
	preview                                       string
	ranges                                        []contracts.MatchRange
	// settingsSection is the settings page a result opens, when the result is
	// a settings section found by its name or by what people call it.
	settingsSection string
}

var paletteTabs = [...]string{"All", "Threads", "Commands", "Files"}

// The palette panel is the outer corner every row inside it derives from:
// R_inner = max(0, R_outer − the padding between them), on the 4 px step the
// shared spacing uses. The panel itself is not padded; each row is inset by
// its own container.
const (
	paletteRadius float32 = 16
	// The tab row pads 6 from the panel: 16 − 6 = 10 → 8.
	paletteTabRadius float32 = 8
	// The footer pads 7 from the panel: 16 − 7 = 9 → 8.
	paletteChipRadius float32 = 8
)

func paletteShortcut(combo string) string {
	if runtime.GOOS != "darwin" {
		return strings.ReplaceAll(strings.ReplaceAll(combo, "Mod+", "Ctrl+"), "Cmd+", "Ctrl+")
	}
	parts := strings.Split(combo, "+")
	if len(parts) == 0 {
		return combo
	}
	value := ""
	for _, modifier := range []struct{ name, glyph string }{{"Ctrl", "⌃"}, {"Alt", "⌥"}, {"Shift", "⇧"}, {"Mod", "⌘"}} {
		for _, part := range parts[:len(parts)-1] {
			if strings.EqualFold(part, modifier.name) {
				value += modifier.glyph
				break
			}
		}
	}
	return value + parts[len(parts)-1]
}
func (a *App) paletteKeyHint(key, label string) {
	ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
		// The chip sits in the footer row, 7 from the panel's edge, so its
		// corners stay concentric with the panel's 16: 16 − 7 = 9 → 8.
		// TODO(mygo 1.0): .Background(sourcePaletteInk(a.palette.Dark, .05)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Height(22), s.Padding(0, 5), s.Gap(4), s.Radius(paletteChipRadius), s.Align(s.Center), s.Background(sourcePaletteInk(a.palette.Dark, .05))).Children(func() {
			switch key {
			case "↑ ↓":
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(assets.Icon("arrow-up")).Style(s.Width(12.5), s.Height(12.5), s.TextColor(a.palette.Muted))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(assets.Icon("arrow-down")).Style(s.Width(12.5), s.Height(12.5), s.TextColor(a.palette.Muted))
			case "↵":
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(assets.Icon("return")).Style(s.Width(12.5), s.Height(12.5), s.TextColor(a.palette.Muted))
			default:
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(key).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
		})
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(label)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
	})
}
func sourcePaletteInk(dark bool, alpha float32) s.Color {
	if dark {
		return s.RGBA(255, 255, 255, alpha)
	}
	return s.RGBA(0, 0, 0, alpha)
}
func sourcePaletteWash(dark bool, alpha float32) s.Color {
	return design.Wash(dark, alpha)
}
func paletteSelection(dark bool) s.Color {
	alpha := float32(.06)
	if dark {
		alpha = .11
	}
	return sourcePaletteWash(dark, alpha)
}
func paletteScrim(dark bool) s.Color {
	alpha := float32(.35)
	if !dark {
		alpha = .32 * (.35 / .60)
	}
	return s.RGBA(0, 0, 0, alpha)
}

func paletteSessionHeight(session contracts.Session, settings contracts.Settings) float32 {
	return design.Sidebar().RowHeight
}

func paletteResultHeight(row paletteRow, settings contracts.Settings) float32 {
	height := max(design.ResultRow().Height, design.TextSize(design.TextBase)*1.5+2*design.ResultRow().PaddingY)
	if row.session != nil {
		height = max(paletteSessionHeight(*row.session, settings), height)
	}
	return height
}

func (a *App) toggleCommandPalette() {
	a.paletteOpen = !a.paletteOpen
	if !a.paletteOpen {
		a.stopPaletteSearch()
		return
	}
	a.paletteQuery = ""
	a.commands.tab, a.commands.selected, a.commands.activeKey = 0, 0, ""
	a.refreshPaletteSearch()
}
func (a *App) stopPaletteSearch() {
	if a.commands.cancel != nil {
		a.commands.cancel()
		a.commands.cancel = nil
	}
	a.commands.generation++
	a.commands.loading = false
}

// refreshPaletteSearch is called by input/open events, never by View.
func (a *App) refreshPaletteSearch() {
	a.stopPaletteSearch()
	p := &a.commands
	p.query, p.projectID, p.error = strings.TrimSpace(a.paletteQuery), a.projectID, ""
	p.result = contracts.WorkspaceSearchResult{}
	if a.sessionID == "" || a.projectID == "" {
		return
	}
	if p.query != "" && len([]rune(p.query)) < 2 {
		return
	}
	service, ok := a.service.(contracts.WorkspaceSearchService)
	if !ok {
		p.error = "Workspace search is unavailable"
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	p.cancel = cancel
	generation := p.generation
	request := contracts.WorkspaceSearchRequest{ProjectID: p.projectID, Query: p.query, FileLimit: 50, ContentLimit: 100, MatchesPerFile: 3, Recent: p.query == ""}
	p.loading = true
	finish := func(result contracts.WorkspaceSearchResult, err error) {
		if a.closed || ctx.Err() != nil || !a.paletteOpen || a.commands.generation != generation {
			return
		}
		p.loading = false
		if err != nil {
			p.error = err.Error()
		} else {
			p.result = result
		}
	}
	if a.win == nil {
		result, err := service.SearchWorkspace(ctx, request)
		// TODO(mygo 1.0): finish reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		finish(err)
		return
	}
	win := a.win
	go func() {
		if request.Query != "" {
			timer := time.NewTimer(80 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
		result, err := service.SearchWorkspace(ctx, request)
		if ctx.Err() != nil {
			return
		}
		win.Update(func() {
			// TODO(mygo 1.0): finish reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			finish(err)
		})
	}()
}
func queryWordsMatch(query, text string) bool {
	text = strings.ToLower(text)
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}
func scorePaletteField(text, term string, weight int) int {
	text = strings.ToLower(text)
	score := 0
	for offset := 0; offset < len(text); {
		at := strings.Index(text[offset:], term)
		if at < 0 {
			break
		}
		at += offset
		bonus := at == 0
		if !bonus {
			previous := []rune(text[:at])
			bonus = !unicode.IsLetter(previous[len(previous)-1]) && !unicode.IsNumber(previous[len(previous)-1])
		}
		if bonus {
			return weight + weight/2
		}
		score = weight
		offset = at + len(term)
	}
	return score
}
func (a *App) paletteThreadScore(session contracts.Session, query string) int {
	fields := []struct {
		text   string
		weight int
	}{{session.Title, 100}, {a.projectNameFor(session.ProjectID), 40}, {session.Branch, 30}, {a.deviceNameFor(session.DeviceID), 20}}
	score := 0
	for _, term := range strings.Fields(strings.ToLower(query)) {
		best := 0
		for _, field := range fields {
			best = max(best, scorePaletteField(field.text, term, field.weight))
		}
		if best == 0 {
			return 0
		}
		score += best
	}
	if session.Archived {
		score /= 2
	}
	return score
}
func (a *App) paletteRows() []paletteRow {
	query := strings.ToLower(strings.TrimSpace(a.paletteQuery))
	tab := a.commands.tab
	var rows []paletteRow
	filesByID := make(map[string]contracts.File, len(a.state.Files))
	for _, file := range a.state.Files {
		if file.ProjectID == a.projectID {
			filesByID[file.ID] = file
		}
	}
	addCommands := func(section string) {
		commands := []paletteRow{{key: "new", title: "New chat", glyph: "pen-new-square", command: "new"}, {key: "project", title: "New project", glyph: "folder", command: "project"}, {key: "settings", title: "Open settings", glyph: "settings", command: "settings"}}
		mode := "dark"
		if a.palette.Dark {
			mode = "light"
		}
		glyph := "moon"
		if mode == "light" {
			glyph = "sun"
		}
		commands = append(commands, paletteRow{key: "theme", title: fmt.Sprintf("Switch to %s theme", mode), glyph: glyph, command: "theme:" + mode})
		if selected := a.currentSession(); selected.ID != "" && !selected.Archived {
			commands = append(commands, paletteRow{key: "archive", title: "Archive thread", glyph: "archive-minimalistic", command: "archive"})
		}
		for _, row := range commands {
			if queryWordsMatch(query, row.title+" "+a.t(row.title)) {
				row.section = section
				rows = append(rows, row)
			}
		}
		if query == "" {
			return
		}
		// A setting is found by what people call it, not only by the page's
		// own name: "font size" reaches Appearance, "notification" reaches
		// Notifications.
		for _, name := range a.sections() {
			scent := name + " " + a.t(name) + " " + settingsScent(name)
			if !queryWordsMatch(query, scent) {
				continue
			}
			rows = append(rows, paletteRow{
				key: "settings-section:" + name, section: section, title: a.t(name),
				subtitle: a.t("Settings"), glyph: settingsIcon(name),
				command: "settings-section:" + name, settingsSection: name,
			})
		}
	}
	addThreads := func(section string, limit int) {
		var sessions []contracts.Session
		scores := make(map[string]int)
		for _, session := range a.state.Sessions {
			if session.ParentSessionID != "" || session.SideChat {
				continue
			}
			if query == "" {
				if session.Archived || session.ID == a.sessionID {
					continue
				}
			} else {
				scores[session.ID] = a.paletteThreadScore(session, query)
				if scores[session.ID] == 0 {
					continue
				}
			}
			sessions = append(sessions, session)
		}
		slices.SortStableFunc(sessions, func(x, y contracts.Session) int {
			if query != "" {
				if n := scores[y.ID] - scores[x.ID]; n != 0 {
					return n
				}
			}
			return y.UpdatedAt.Compare(x.UpdatedAt)
		})
		for _, session := range sessions[:min(limit, len(sessions))] {
			rows = append(rows, paletteRow{key: "thread:" + session.ID, section: section, title: session.Title, session: &session})
		}
	}
	addFiles := func(section string, limit int) {
		if a.sessionID == "" {
			return
		}
		seen := map[string]bool{}
		matches := slices.Clone(a.commands.result.Files)
		if query == "" {
			matches = append(a.workspace.RecentFiles(), matches...)
		}
		count := 0
		for _, found := range matches {
			if seen[found.FileID] {
				continue
			}
			seen[found.FileID] = true
			if file, ok := filesByID[found.FileID]; ok {
				if query == "" && file.Kind == "directory" {
					continue
				}
				rows = append(rows, paletteRow{key: "file:" + file.ID, section: section, title: path.Base(file.Path), subtitle: path.Dir(file.Path), file: &file})
				count++
			}
			if count >= limit {
				break
			}
		}
	}
	addContent := func(limit int) {
		for _, found := range a.commands.result.Content[:min(limit, len(a.commands.result.Content))] {
			if file, ok := filesByID[found.FileID]; ok {
				rows = append(rows, paletteRow{key: fmt.Sprintf("content:%s:%d", found.FileID, found.Line), section: "In Files", title: fmt.Sprintf("%s:%d", found.Path, found.Line), file: &file, line: found.Line, column: found.Column, preview: found.Text, ranges: found.Ranges})
			}
		}
	}
	switch tab {
	case 0:
		if query == "" {
			addFiles("Recent Files", 5)
			addCommands("Quick Actions")
			addThreads("Recent Threads", 5)
		} else {
			addThreads("Threads", 5)
			addCommands("Commands")
			addFiles("Files", 5)
			addContent(5)
		}
	case 1:
		if query == "" {
			addThreads("Recent Threads", 50)
		} else {
			addThreads("Threads", 50)
		}
	case 2:
		if query == "" {
			addCommands("Quick Actions")
		} else {
			addCommands("Commands")
		}
	case 3:
		if query == "" {
			addFiles("Recent Files", 50)
		} else {
			addFiles("Files", 50)
			addContent(100)
		}
	}
	return rows
}
func (a *App) activatePalette(row paletteRow) {
	if strings.HasPrefix(row.command, "theme:") {
		a.state.Settings.Appearance.Mode = strings.TrimPrefix(row.command, "theme:")
		a.saveSettings()
		return
	}
	a.paletteOpen = false
	a.stopPaletteSearch()
	switch row.command {
	case "new":
		a.newConversation()
	case "project":
		a.openNewProject()
	case "settings":
		a.navigate("settings")
	case "archive":
		a.archiveSidebarSession(a.sessionID)
	}
	if row.settingsSection != "" {
		a.navigate("settings")
		a.selectSettingsSection(row.settingsSection)
	}
	if row.session != nil {
		a.navigate("chat/" + row.session.ID)
	}
	if row.file != nil {
		if row.file.Kind == "directory" {
			a.setPanel(2, true)
			a.workspace.RevealFile(row.file.ID)
		} else {
			a.workspace.OpenFileAt(row.file.ID, row.line, row.column)
		}
	}
}
func (a *App) commandPalette() {
	c := ui.Current()
	if !a.paletteOpen {
		a.stopPaletteSearch()
		return
	}
	p := &a.commands
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep a.paletteOpen in a *ui.Signal and pass it
	ui.DialogBase(&a.paletteOpen, func(back, panel ui.Element) {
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
		panel.Label(tr("Command palette")).Width(min(560, width-32)).Radius(paletteRadius).Border(1, a.palette.Border).Background(a.palette.Raised).Clip()
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			var input ui.Element
			designsystem.SearchHeader(a.palette.Border, a.palette.Muted, func() {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				input = designsystem.SearchInput(c.Key("command-search"), &a.paletteQuery).Bind(&p.input).Label(tr("Command search")).Placeholder(tr("Search anything…")).OnChange(func() { p.selected = 0; p.activeKey = ""; a.refreshPaletteSearch() })
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(paletteShortcut("Mod+K")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			})
			changeTab := func(index int) {
				p.tab = index
				p.selected = 0
				p.activeKey = ""
				p.list.ScrollTo(0, s.Start)
				p.input.Focus()
			}
			// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Padding(6, 12), s.Gap(4), s.Wrap(true), s.BorderColor(a.palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, title := range paletteTabs {
					key := ui.Key1 + ui.Key(i)
					row := ui.ButtonBase().Key(fmt.Sprintf("command-tab-%d", i)).Label(tr("Command tab: ")+tr(title)).KeyShortcuts(ui.Cmd, key).Style(s.Padding(4, 8), s.Height(max(26, design.TextSize(design.TextBase)*1.5+8)), s.Radius(paletteTabRadius), s.Gap(6), s.Align(s.Center)).OnClick(func() { changeTab(i) })
					if p.tab == i {
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						row.Background(sourcePaletteWash(a.palette.Dark, .1))
					}
					row.Children(func() {
						ui.Text(tr(title)).Style(s.FontSize(design.TextSize(design.TextBase)))
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(paletteShortcut(fmt.Sprintf("Mod+%d", i+1))).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
					})
				}
			})
			rows := a.paletteRows()
			if p.activeKey != "" {
				for i, row := range rows {
					if row.key == p.activeKey {
						p.selected = i
						break
					}
				}
			}
			p.selected = max(0, min(max(0, len(rows)-1), p.selected))
			execute := func() {
				if p.selected < len(rows) {
					a.activatePalette(rows[p.selected])
				}
			}
			move := func(delta int) {
				if len(rows) > 0 {
					p.selected = (p.selected + delta + len(rows)) % len(rows)
					p.activeKey = rows[p.selected].key
					p.list.ScrollTo(p.selected, s.Center)
				}
			}
			input.OnShortcut(0, ui.KeyDown, func() { move(1) }).OnShortcut(0, ui.KeyUp, func() { move(-1) }).OnSubmit(execute).OnShortcut(0, ui.KeyTab, func() { changeTab((p.tab + 1) % 4) }).OnShortcut(ui.Shift, ui.KeyTab, func() { changeTab((p.tab + 3) % 4) })
			// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
			input.HandleInput(func(event ui.InputEvent) bool {
				return event.Kind == ui.InputKeyDown && event.Key == ui.KeyEnter && event.Repeat
			})
			for i, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4} {
				input.OnShortcut(ui.Ctrl, key, func() { changeTab(i) }).OnShortcut(ui.Super, key, func() { changeTab(i) })
			}
			p.list.Key = func(i int) any { return "command-list-row:" + rows[i].key }
			p.list.Label = func(i int) string { return a.paletteRowTitle(rows[i]) }
			listHeight := float32(0)
			for i, row := range rows {
				if i == 0 || rows[i-1].section != row.section {
					listHeight += 20
					if i > 0 {
						listHeight += 16
					}
				}
				listHeight += paletteResultHeight(row, a.state.Settings)
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(rows) > 0 {
				// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
				// TODO(mygo 1.0): .Height(min(maxResults, listHeight+16)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.List(&p.list, len(rows), func(i int) {
					row := rows[i]
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						if i == 0 || rows[i-1].section != row.section {
							if i > 0 {
								// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(a.palette.Border), s.Margin(8, 0))
							}
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
							ui.Text(tr(row.section)).Style(s.Height(max(float32(20), design.TextSize(design.TextSmall)+6)), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted)).Padding(2, 16, 4)
						}
						a.paletteResult(row, i, p.selected == i, execute)
					})
				}).Label(tr("Command results")).Style(s.Height(min(maxResults, listHeight+16)), s.Padding(8, 0), s.Gap(2), s.Width(s.Fill))
			} else {
				ui.Column().Style(s.Padding(24, 16), s.Gap(6), s.Align(s.Center)).Children(func() {
					title, hint := "No results", ""
					if p.tab == 0 {
						hint = "Try a command, conversation title, or file name."
					}
					switch {
					case p.error != "":
						title, hint = "Search unavailable", p.error
					case p.loading:
						title, hint = "Searching…", ""
					case p.tab == 3:
						query := strings.TrimSpace(a.paletteQuery)
						if query == "" {
							title, hint = "No recent files", "Files you open or change in this workspace show up here."
						} else if len([]rune(query)) < 2 {
							title = "Enter at least two characters to search files."
						}
					}
					label := tr(title)
					ui.Text(label).Role(ui.RoleStatus).Label(label)
					if hint != "" {
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(tr(hint)).Style(s.TextColor(a.palette.Muted))
					}
				})
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(rows) > 0 && (p.loading || p.error != "") {
				status := "Searching…"
				if p.error != "" {
					status = p.error
				}
				label := tr(status)
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(label).Role(ui.RoleStatus).Label(label).Style(s.Padding(4, 16), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if p.result.Truncated {
				label := tr("Search reached its limit; narrow the query.")
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(label).Role(ui.RoleStatus).Label(label).Style(s.Padding(4, 16), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
			// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Padding(7, 16), s.Gap(12), s.BorderColor(a.palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				a.paletteKeyHint("↑ ↓", "Navigate")
				a.paletteKeyHint("↵", "Open")
				a.paletteKeyHint("Esc", "Close")
			})
		})
	})
}
func (a *App) paletteResult(row paletteRow, index int, selected bool, execute func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, 8)).Children(func() { a.paletteResultRow(row, index, selected, execute) })
}
func (a *App) paletteResultRow(row paletteRow, index int, selected bool, execute func()) {
	c := ui.Current()
	height := paletteResultHeight(row, a.state.Settings)
	// The subtitle says where a match lives: the project, branch or setting a
	// result belongs to. Assistive tech hears it too, so the row carries the
	// same scent as the pixels.
	spoken := tr("Command: ") + a.paletteRowTitle(row)
	where := row.subtitle
	if row.session != nil {
		where = a.projectNameFor(row.session.ProjectID)
	}
	if where != "" && where != "." {
		spoken += ", " + where
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	button := designsystem.ResultRow(c.Key(row.key), designsystem.CommandPaletteResultRow, height, selected, paletteSelection(a.palette.Dark), a.palette.Hover).
		Label(spoken).OnClick(func() { a.commands.selected = index; execute() })
	button.HandleInput(func(event ui.InputEvent) bool {
		// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
		if event.Kind == ui.InputPointerMove && event.Button < 0 {
			a.commands.selected = index
			a.commands.activeKey = row.key
			return true
		}
		return false
	})
	button.Children(func() {
		if row.session != nil {
			a.paletteThread(*row.session)
			return
		}
		if row.file != nil {
			ui.Image(workbench.FileIcon(*row.file, a.palette.Dark)).Style(s.Width(16), s.Height(16))
		} else {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(assets.Icon(row.glyph)).Style(s.Width(16), s.Height(16), s.TextColor(a.palette.Muted))
		}
		title := paletteHighlight(a.paletteRowTitle(row), a.paletteQuery, a.palette.Accent).Style(s.SingleLine(true), s.MinWidth(0), s.MaxWidth(240), s.FontSize(design.TextSize(design.TextBase)))
		if row.command != "" {
			// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
			title.Grow(1).MaxWidth(10000)
			bindingID := ""
			switch row.command {
			case "new":
				bindingID = "newSession"
			case "project":
				bindingID = "newProject"
			case "archive":
				bindingID = "archiveSession"
			}
			combo := ""
			if row.command == "settings" {
				combo = "Mod+,"
			}
			for _, binding := range a.state.Settings.Shortcuts {
				if binding.ID == bindingID {
					combo = binding.Keys
					break
				}
			}
			if combo != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(paletteShortcut(combo)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
		}
		if row.preview != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			paletteHighlightRanges(row.preview, row.ranges, a.palette.Accent).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.Font("Geist Mono"), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Text))
		} else if row.subtitle != "" && row.subtitle != "." {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(row.subtitle).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(a.palette.Muted))
		}
	})
}

func paletteHighlight(text, query string, color s.Color) ui.Element {
	return paletteHighlightRanges(text, contracts.SearchRanges(text, query), color)
}
func paletteHighlightRanges(text string, ranges []contracts.MatchRange, color s.Color) ui.Element {
	c := ui.Current()
	var spans []ui.Span
	offset := 0
	for _, match := range ranges {
		if match.Start < offset || match.End > len(text) || match.End < match.Start {
			continue
		}
		if match.Start > offset {
			spans = append(spans, ui.Span{Text: text[offset:match.Start]})
		}
		alpha := float32(.10)
		if c.Theme().Dark {
			alpha = .12
		}
		spans = append(spans, ui.Span{Text: text[match.Start:match.End], Style: s.Of(s.TextColor(color), s.Background(color.Alpha(alpha)), s.Radius(3))})
		offset = match.End
	}
	spans = append(spans, ui.Span{Text: text[offset:]})
	return ui.Spans(spans)
}
func (a *App) paletteThread(session contracts.Session) {
	settings := a.state.Settings
	ui.Row().Style(s.Height(max(float32(17), design.TextSize(design.TextBase)*1.5)), s.Gap(4), s.MinWidth(0), s.Align(s.Center)).Children(func() {
		a.sidebarStatusGlyph(session)
		if settings.ShowIcons {
			icon("folder", 13)
		}
		paletteHighlight(session.Title, a.paletteQuery, a.palette.Accent).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(design.TextSize(design.TextBase)))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if project := a.projectNameFor(session.ProjectID); project != "" && project != "." {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(project).Style(s.NoShrink(true), s.SingleLine(true), s.MaxWidth(160), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		}
		a.sidebarSessionCorner(session, false)
	})
}

// settingsScent is what people call a settings page before they know its
// name. Each line adds the everyday words a search should still match.
func settingsScent(section string) string {
	switch section {
	case "General":
		return "language region updates startup general settings 语言 区域 更新 启动"
	case "Appearance":
		return "font size text size scale zoom bigger text theme dark light colors 字体 字号 大小 缩放 主题 深色 浅色 颜色"
	case "Notifications":
		return "notification alert banner reminder sound 通知 提醒 提示 声音"
	case "Devices":
		return "device host pair 设备 主机 配对"
	case "Shortcuts":
		return "keyboard shortcut hotkey key binding 快捷键 键盘 按键"
	case "Providers", "Model settings":
		return "model provider api key endpoint 模型 供应商 接口 密钥"
	case "Memory":
		return "memory remember 记忆 记住"
	case "Privacy":
		return "privacy data telemetry 隐私 数据"
	case "About":
		return "about version update 关于 版本"
	case "Archived sessions":
		return "archive archived deleted restore 归档 已归档 恢复"
	}
	return ""
}
