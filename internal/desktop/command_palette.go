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
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type commandPaletteState struct {
	tab                     int
	selected                int
	activeKey               string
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
		ui.Row().Style(s.Height(22), s.Padding(0, 5), s.Gap(4), s.Radius(paletteChipRadius), s.Align(s.Center), s.Background(sourcePaletteInk(a.palette.Dark, .05))).Children(func() {
			switch key {
			case "↑ ↓":
				ui.Icon(assets.Icon("arrow-up")).Style(s.Width(12.5), s.Height(12.5), s.TextColor(a.palette.Muted))
				ui.Icon(assets.Icon("arrow-down")).Style(s.Width(12.5), s.Height(12.5), s.TextColor(a.palette.Muted))
			case "↵":
				ui.Icon(assets.Icon("return")).Style(s.Width(12.5), s.Height(12.5), s.TextColor(a.palette.Muted))
			default:
				ui.Text(key).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
		})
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

func (a *App) paletteVisibility() *ui.Signal[bool] {
	if a.paletteOpen == nil {
		a.paletteOpen = ui.NewSignal(false)
	}
	return a.paletteOpen
}

func (a *App) refreshPaletteView() {
	if a.paletteRevision != nil {
		a.paletteRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (a *App) toggleCommandPalette() {
	open := a.paletteVisibility()
	open.Set(!open.Peek())
	if !a.paletteVisibility().Peek() {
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
	defer a.refreshPaletteView()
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
	request := contracts.WorkspaceSearchRequest{ProjectID: p.projectID, Query: p.query, FileLimit: 50, ContentLimit: 100, MatchesPerFile: 3}
	p.loading = true
	finish := func(result contracts.WorkspaceSearchResult, err error) {
		if a.closed || ctx.Err() != nil || !a.paletteVisibility().Peek() || a.commands.generation != generation {
			return
		}
		defer a.refreshPaletteView()
		p.loading = false
		if err != nil {
			p.error = err.Error()
		} else {
			p.result = result
		}
	}
	if a.win == nil {
		result, err := service.SearchWorkspace(ctx, request)
		finish(result, err)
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
			finish(result, err)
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
		// Every drop semantic has a keyboard equivalent here (section 11):
		// open a conversation beside this one, insert it as a reference, move
		// this conversation to the next pane.
		if query != "" || tab == 2 {
			a.palettePaneRows(&rows, section, query)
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

// palettePaneRows are the split commands: the keyboard path to what a drag
// does, so a pointer is never the only way to split or reference (section 11).
func (a *App) palettePaneRows(rows *[]paletteRow, section, query string) {
	add := func(row paletteRow) {
		if queryWordsMatch(query, row.title+" "+a.t(row.title)) {
			row.section = section
			*rows = append(*rows, row)
		}
	}
	if a.sessionID != "" {
		if len(a.paneUndo) > 0 {
			// Undoing a layout change is the keyboard path to what the seams do
			// (section 11): content edits never enter this stack.
			add(paletteRow{key: "pane-undo", title: "Undo the last layout change", glyph: "alt-arrow-left", command: "pane:undo"})
		}
		if len(worklayout.Leaves(a.paneRegion().tree)) > 1 {
			add(paletteRow{key: "pane-move", title: "Move this conversation to the next pane", glyph: "pane-split", command: "pane:move"})
		}
		// A terminal or workspace leaf has no drag source of its own in the layout
		// commands, so the palette is their keyboard path (section 11): the same
		// split the edge drop of its tab makes.
		for _, terminal := range a.state.Terminals {
			if a.projectID != "" && terminal.ProjectID != a.projectID {
				continue
			}
			title := terminal.Title
			if title == "" {
				title = terminal.ID
			}
			add(paletteRow{key: "pane-terminal:" + terminal.ID, title: fmt.Sprintf("Open “%s” on the right", title), glyph: "terminal", command: "pane:terminal:" + terminal.ID})
		}
		add(paletteRow{key: "pane-workspace", title: "Open a workspace on the right", glyph: "pane-split", command: "pane:workspace"})
	}
	// The per-conversation rows answer a query, like a setting found by its
	// name, so an empty palette stays a short list of what people do most.
	if query == "" {
		return
	}
	for _, session := range a.state.Sessions {
		if session.ID == "" || session.ID == a.sessionID || session.Archived || session.ParentSessionID != "" || session.SideChat {
			continue
		}
		if _, inPane := a.paneSessionLeaf(session.ID); a.sessionID != "" && !inPane {
			add(paletteRow{key: "pane-split:" + session.ID, title: fmt.Sprintf("Open “%s” on the right", session.Title), glyph: "pane-split", command: "pane:split:" + session.ID})
		}
		add(paletteRow{key: "pane-reference:" + session.ID, title: fmt.Sprintf("Reference “%s” here", session.Title), glyph: "chat-round-line", command: "pane:reference:" + session.ID})
	}
}

// runPaneCommand runs one split command from the palette. It is the same layer
// the pointer uses: the leaf decides what it takes, so a command can never do
// what a drop of the same payload would not.
func (a *App) runPaneCommand(c *ui.Context, command string) bool {
	if a.sessionID == "" && !strings.HasPrefix(command, "pane:reference:") {
		return false
	}
	switch {
	case command == "pane:undo":
		a.undoPaneLayout(c)
		return true
	case command == "pane:move":
		leaves := worklayout.Leaves(a.paneRegion().tree)
		if len(leaves) < 2 {
			return true
		}
		for i, leaf := range leaves {
			if leaf.ID != a.paneRegion().active {
				continue
			}
			next := leaves[(i+1)%len(leaves)]
			if a.movePane(leaf.ID, next.ID, worklayout.SideRight) {
				a.activateLeaf(leaf.ID)
			}
			return true
		}
		return true
	case strings.HasPrefix(command, "pane:terminal:"):
		a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, strings.TrimPrefix(command, "pane:terminal:"))
		return true
	case command == "pane:workspace":
		a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{})
		return true
	case strings.HasPrefix(command, "pane:split:"):
		a.openSessionBeside(strings.TrimPrefix(command, "pane:split:"))
		return true
	case strings.HasPrefix(command, "pane:reference:"):
		session := strings.TrimPrefix(command, "pane:reference:")
		ref := contracts.PromptReference{Kind: "session", ID: session, Label: ""}
		if found, ok := a.sessionByID(session); ok {
			ref.Label = found.Title
		}
		a.insertPaneReference(c, a.visibleChatPane(), ref)
		return true
	}
	return false
}

func (a *App) activatePalette(row paletteRow) {
	if strings.HasPrefix(row.command, "theme:") {
		a.state.Settings.Appearance.Mode = strings.TrimPrefix(row.command, "theme:")
		a.saveSettings()
		return
	}
	a.paletteVisibility().Set(false)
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
	if strings.HasPrefix(row.command, "pane:") {
		a.runPaneCommand(nil, row.command)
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
	open := a.paletteVisibility()
	if a.paletteRevision == nil {
		a.paletteRevision = ui.NewSignal(uint64(0))
	}
	ui.Watch(open.Get, func(shown, previous bool) {
		if previous && !shown {
			a.stopPaletteSearch()
		}
	})
	p := &a.commands
	designsystem.Modal(open, paletteScrim(a.palette.Dark), func(back, panel ui.Element) {
		viewport := c.Size()
		maxResults := func() float32 { return max(100, min(360, viewport.Get().Height-180)) }
		back.Style(s.Justify(s.Start), s.Dynamic(func() s.Attr {
			return s.Padding(max(54, (viewport.Get().Height-maxResults()-120)/2), 0, 0)
		}))
		panel.Label(tr("Command palette")).Style(s.Width(func() float32 {
			return min(560, max(1, viewport.Get().Width-32))
		}), s.Radius(paletteRadius), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Raised), s.Overflow(s.Clip))
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			var input *ui.TextInputElement
			selected := ui.NewSignal(0)
			var reveal func(int)
			designsystem.SearchHeader(a.palette.Border, a.palette.Muted, func() {
				input = designsystem.SearchInput(&a.paletteQuery).Placeholder(tr("Search anything…")).OnChange(func() { p.selected = 0; p.activeKey = ""; selected.Set(0); a.refreshPaletteSearch() })
				input.Key("command-search").Label(tr("Command search")).AutoFocus()
				ui.Text(paletteShortcut("Mod+K")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			})
			activeTab := ui.NewSignal(p.tab)
			ui.Watch(a.paletteRevision.Get, func(_, _ uint64) { activeTab.Set(p.tab) })
			changeTab := func(index int) {
				p.tab = index
				p.selected = 0
				p.activeKey = ""
				selected.Set(0)
				a.refreshPaletteView()
				input.Focus()
			}
			ui.Row().Style(s.Padding(6, 12), s.Gap(4), s.Wrap(true), s.BorderColor(a.palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				for i, title := range paletteTabs {
					key := ui.Key1 + ui.Key(i)
					row := ui.ButtonBase().Key(fmt.Sprintf("command-tab-%d", i)).Label(tr("Command tab: ")+tr(title)).KeyShortcuts(ui.Cmd, key).Style(s.Padding(4, 8), s.Height(max(26, design.TextSize(design.TextBase)*1.5+8)), s.Radius(paletteTabRadius), s.Gap(6), s.Align(s.Center)).OnClick(func() { changeTab(i) })
					row.Checked(func() bool { return activeTab.Get() == i })
					row.Children(func() {
						designsystem.TabMark(activeTab, i, func(painter *ui.Painter, r ui.Rect) {
							painter.Fill(r, sourcePaletteWash(a.palette.Dark, .1), paletteTabRadius)
						})
						ui.Text(tr(title)).Style(s.FontSize(design.TextSize(design.TextBase)))
						ui.Text(paletteShortcut(fmt.Sprintf("Mod+%d", i+1))).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
					})
				}
			})
			execute := func() {
				rows := a.paletteRows()
				if p.selected >= 0 && p.selected < len(rows) {
					a.activatePalette(rows[p.selected])
				}
			}
			move := func(delta int) {
				rows := a.paletteRows()
				if len(rows) > 0 {
					p.selected = (p.selected + delta + len(rows)) % len(rows)
					p.activeKey = rows[p.selected].key
					selected.Set(p.selected)
					if reveal != nil {
						reveal(p.selected)
					}
				}
			}
			input.OnSubmit(execute)
			input.OnKey(func(event ui.KeyEvent) bool { return event.Key == ui.KeyEnter && event.Repeat })
			input.OnShortcut(0, ui.KeyDown, func() { move(1) }).OnShortcut(0, ui.KeyUp, func() { move(-1) }).
				OnShortcut(0, ui.KeyTab, func() { changeTab((p.tab + 1) % 4) }).OnShortcut(ui.Shift, ui.KeyTab, func() { changeTab((p.tab + 3) % 4) })
			for i, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4} {
				input.OnShortcut(ui.Ctrl, key, func() { changeTab(i) }).OnShortcut(ui.Super, key, func() { changeTab(i) })
			}
			ui.DynamicOn(a.paletteRevision.Get, func(uint64) {
				rows := a.paletteRows()
				for i, row := range rows {
					if row.key == p.activeKey {
						p.selected = i
						break
					}
				}
				p.selected = max(0, min(max(0, len(rows)-1), p.selected))
				ui.OnCleanup(func() { reveal = nil })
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
				if len(rows) > 0 {
					list := ui.List(rows, func(row paletteRow) string { return "list-item:" + row.key }, func(row paletteRow, native ui.ListRow) {
						i := native.Index()
						ui.Column().Style(s.Width(s.Fill)).Children(func() {
							if i == 0 || rows[i-1].section != row.section {
								if i > 0 {
									ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(a.palette.Border), s.Margin(8, 0))
								}
								ui.Text(tr(row.section)).Style(s.Height(max(float32(20), design.TextSize(design.TextSmall)+6)), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted)).Style(s.Padding(2, 16, 4))
							}
							ui.DynamicOn(func() bool { return selected.Get() == i }, func(active bool) { a.paletteResult(row, i, active, execute) })
						})
					}).RowLabel(a.paletteRowTitle)
					reveal = func(i int) { list.ScrollTo(i, s.Center) }
					list.Label(tr("Command results")).Style(s.Height(func() float32 { return min(maxResults(), listHeight+16) }), s.Padding(8, 0), s.Gap(2), s.Width(s.Fill))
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
								title = "No recent files"
							} else if len([]rune(query)) < 2 {
								title = "Enter at least two characters to search files."
							}
						}
						label := tr(title)
						ui.Text(label).Role(ui.RoleStatus).Label(label)
						if hint != "" {
							ui.Text(tr(hint)).Style(s.TextColor(a.palette.Muted))
						}
					})
				}
				if len(rows) > 0 && (p.loading || p.error != "") {
					status := "Searching…"
					if p.error != "" {
						status = p.error
					}
					label := tr(status)
					ui.Text(label).Role(ui.RoleStatus).Label(label).Style(s.Padding(4, 16), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				}
				if p.result.Truncated {
					label := tr("Search reached its limit; narrow the query.")
					ui.Text(label).Role(ui.RoleStatus).Label(label).Style(s.Padding(4, 16), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				}
			})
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
	button := designsystem.ResultRow(designsystem.CommandPaletteResultRow, height, selected, paletteSelection(a.palette.Dark), a.palette.Hover).Key(row.key).
		Label(spoken).OnClick(func() { a.commands.selected = index; execute() })
	button.OnPointerMove(func(_, _ float32) {
		a.commands.selected = index
		a.commands.activeKey = row.key
	})
	button.Children(func() {
		if row.session != nil {
			a.paletteThread(*row.session)
			return
		}
		if row.file != nil {
			ui.Image(workbench.FileIcon(*row.file, a.palette.Dark)).Style(s.Width(16), s.Height(16))
		} else {
			ui.Icon(assets.Icon(row.glyph)).Style(s.Width(16), s.Height(16), s.TextColor(a.palette.Muted))
		}
		title := paletteHighlight(a.paletteRowTitle(row), a.paletteQuery, a.palette.Accent).Style(s.SingleLine(true), s.MinWidth(0), s.MaxWidth(240), s.FontSize(design.TextSize(design.TextBase)))
		if row.command != "" {
			title.Style(s.Grow(1), s.MaxWidth(10000))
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
				ui.Text(paletteShortcut(combo)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
		}
		if row.preview != "" {
			paletteHighlightRanges(row.preview, row.ranges, a.palette.Accent).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.Font("Ioskeley Mono"), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Text))
		} else if row.subtitle != "" && row.subtitle != "." {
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
		if ui.Untrack(c.Theme).Dark {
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
		if project := a.projectNameFor(session.ProjectID); project != "" && project != "." {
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
	case "About":
		return "about version update 关于 版本"
	case "Archived sessions":
		return "archive archived deleted restore 归档 已归档 恢复"
	}
	return ""
}
