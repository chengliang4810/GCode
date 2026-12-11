package workbench

import (
	"context"
	"strings"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fileSearchState struct {
	result     contracts.WorkspaceSearchResult
	selected   int
	rows       []contracts.File
	collapsed  map[string]bool
	workspace  fileExplorerControls
	dock       fileExplorerControls
	loading    bool
	error      string
	generation uint64
	cancel     context.CancelFunc
}

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type fileExplorerControls struct {
	input ui.Handle
	tree  ui.Handle
	list  ui.ListState
}

func (s *State) cancelFileSearch() {
	if s.search.cancel != nil {
		s.search.cancel()
		s.search.cancel = nil
	}
	s.search.generation++
	s.search.loading = false
}
func (s *State) clearFileSearch() {
	s.cancelFileSearch()
	s.fileSearch = ""
	s.search.result = contracts.WorkspaceSearchResult{}
	s.search.rows = nil
	s.search.selected = 0
}

// refreshFileSearch is an input event handler, never called while building View.
func (s *State) refreshFileSearch() {
	s.cancelFileSearch()
	s.search.result = contracts.WorkspaceSearchResult{}
	s.search.rows = nil
	s.search.collapsed = map[string]bool{}
	s.search.selected = 0
	s.search.error = ""
	if strings.TrimSpace(s.fileSearch) == "" {
		return
	}
	if s.sessionFiles.active {
		s.refreshSessionFileSearch()
		return
	}
	service, ok := s.backend.(contracts.WorkspaceSearchService)
	if !ok {
		s.search.error = "Workspace search is unavailable"
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.search.cancel = cancel
	s.search.loading = true
	generation := s.search.generation
	projectID := s.ProjectID
	request := contracts.WorkspaceSearchRequest{ProjectID: projectID, Query: s.fileSearch, FileLimit: 200, NamesOnly: true, IncludeHidden: s.snapshot.Settings.Files.ShowHidden}
	finish := func(result contracts.WorkspaceSearchResult, err error) {
		defer cancel()
		if s.closed.Load() || ctx.Err() != nil || s.search.generation != generation || s.ProjectID != projectID {
			return
		}
		s.search.loading, s.search.cancel = false, nil
		if err != nil {
			s.search.error = err.Error()
		} else {
			s.search.result = result
			s.rebuildSearchRows()
		}
	}
	if s.win == nil {
		result, err := service.SearchWorkspace(ctx, request)
		finish(result, err)
		return
	}
	win := s.win
	go func() {
		timer := time.NewTimer(200 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		result, err := service.SearchWorkspace(ctx, request)
		if ctx.Err() != nil {
			return
		}
		win.Update(func() { finish(result, err) })
	}()
}

func (s *State) refreshSessionFileSearch() {
	ctx, cancel := context.WithCancel(s.ctx)
	s.search.cancel, s.search.loading = cancel, true
	query := strings.ToLower(strings.TrimSpace(s.fileSearch))
	files, projectID, hidden := s.explorerFiles(), s.ProjectID, s.snapshot.Settings.Files.ShowHidden
	generation := s.search.generation
	finish := func(result contracts.WorkspaceSearchResult) {
		defer cancel()
		if s.closed.Load() || ctx.Err() != nil || s.search.generation != generation || s.ProjectID != projectID {
			return
		}
		s.search.loading, s.search.cancel = false, nil
		s.search.result = result
		s.rebuildSearchRows()
	}
	work := func() contracts.WorkspaceSearchResult {
		result := contracts.WorkspaceSearchResult{}
		for _, file := range files {
			if ctx.Err() != nil {
				break
			}
			if visibleFileFor(file, projectID, hidden) && strings.Contains(strings.ToLower(file.Path), query) {
				if len(result.Files) == 200 {
					result.Truncated = true
					break
				}
				result.Files = append(result.Files, contracts.FileSearchMatch{FileID: file.ID, Path: file.Path, Kind: file.Kind})
			}
		}
		return result
	}
	if s.win == nil {
		finish(work())
		return
	}
	window := s.win
	go func() {
		timer := time.NewTimer(200 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		result := work()
		if ctx.Err() == nil {
			window.Update(func() { finish(result) })
		}
	}()
}
func (s *State) rebuildSearchRows() {
	s.filesIn("") // Prepare the same versioned hierarchy used by the explorer.
	files := s.explorerFiles()
	included := map[string]bool{}
	for _, found := range s.search.result.Files {
		id := found.FileID
		for {
			index, ok := s.fileByID[id]
			if !ok || index >= len(files) {
				break
			}
			file := files[index]
			if included[file.ID] {
				break
			}
			included[file.ID] = true
			if file.ParentID == "" {
				break
			}
			id = file.ParentID
		}
	}
	s.search.rows = nil
	var walk func(string)
	walk = func(parent string) {
		for _, file := range s.filesIn(parent) {
			if !included[file.ID] {
				continue
			}
			s.search.rows = append(s.search.rows, file)
			if file.Kind == "directory" && !s.search.collapsed[file.ID] {
				walk(file.ID)
			}
		}
	}
	walk("")
	s.search.selected = max(0, min(max(0, len(s.search.rows)-1), s.search.selected))
}
func (s *State) moveFileSearch(delta int, controls *fileExplorerControls) {
	if len(s.search.rows) > 0 {
		s.search.selected = max(0, min(len(s.search.rows)-1, s.search.selected+delta))
		controls.list.ScrollTo(s.search.selected, style.Center)
	}
}
func (s *State) activateFileSearch() {
	if s.search.selected >= len(s.search.rows) {
		return
	}
	file := s.search.rows[s.search.selected]
	if file.Kind == "directory" {
		s.search.collapsed[file.ID] = !s.search.collapsed[file.ID]
		s.rebuildSearchRows()
		return
	}
	s.openExplorerFile(file)
}
func (s *State) fileSearchResults(host string, controls *fileExplorerControls) {
	p := s.palette()
	q := &s.search
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(q.rows) == 0 {
		label := "No files found."
		if q.loading {
			label = "Searching…"
		} else if q.error != "" {
			label = q.error
		} else if q.result.Truncated {
			label = "Search reached its limit; narrow the query."
		}
		// TODO(mygo 1.0): .TextColor(p.Faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(label)).Style(style.Padding(20, 10), style.TextColor(p.Faint), style.FontSize(design.TextSize(design.TextBase)))
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if q.result.Truncated {
		// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Search reached its limit; narrow the query.")).Style(style.Padding(5, 10), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(p.Muted))
	}
	controls.list.Key = func(i int) any { return q.rows[i].ID }
	controls.list.Label = func(i int) string { return q.rows[i].Name }
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	ui.List(&controls.list, len(q.rows), func(i int) {
		file := q.rows[i]
		depth := strings.Count(strings.Trim(file.Path, "/"), "/")
		// TODO(mygo 1.0): .Padding(8 + 14*float32(depth)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		button := ui.ButtonBase().Label(file.Name).Style(style.Height(27), style.Width(style.Fill), style.Padding(0, 8, 0, 8+14*float32(depth)), style.Gap(4), style.Align(style.Center)).Drag(FileDrag{ID: file.ID, ProjectID: file.ProjectID, Path: file.Path, Directory: file.Kind == "directory"}).OnClick(func() { q.selected = i; s.activateFileSearch() }).ContextMenu(func(menu *ui.Menu) { s.fileContext(file, menu, host) })
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if i == q.selected {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			button.Background(sourceInk(p.Dark, .1))
		} else if button.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			button.Background(sourceInk(p.Dark, .055))
		}
		button.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if file.Kind == "directory" {
				glyph := "alt-arrow-down"
				if q.collapsed[file.ID] {
					glyph = "alt-arrow-right"
				}
				ui.Icon(assets.Icon(glyph)).Style(style.Width(14), style.Height(14))
			} else {
				ui.Box().Style(style.Width(14), style.Height(14))
			}
			ui.Image(sourceFileIcon(file, file.Kind == "directory" && !q.collapsed[file.ID], p.Dark)).Style(style.Width(14), style.Height(14))
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(file.Name).Style(style.SingleLine(true), style.MinWidth(0), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(p.Muted))
		})
	}).Label(tr("Fuzzy workspace file results")).Style(style.Grow(1), style.Width(style.Fill))
}
