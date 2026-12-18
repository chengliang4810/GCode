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
	selected   *ui.Signal[int]
	revision   *ui.Signal[uint64]
	query      *ui.Signal[string]
	rows       []contracts.File
	collapsed  map[string]bool
	workspace  fileExplorerControls
	dock       fileExplorerControls
	loading    bool
	error      string
	generation uint64
	cancel     context.CancelFunc
}

type fileExplorerControls struct {
	scroll *ui.ScrollState
}

func (s *State) fileSearchQuery() *ui.Signal[string] {
	if s.search.query == nil {
		s.search.query = ui.NewSignal(s.fileSearch)
	}
	return s.search.query
}

const fileSearchRowHeight = 27

func (q *fileSearchState) selection() *ui.Signal[int] {
	if q.selected == nil {
		q.selected = ui.NewSignal(0)
	}
	return q.selected
}

func (q *fileSearchState) changes() *ui.Signal[uint64] {
	if q.revision == nil {
		q.revision = ui.NewSignal(uint64(0))
	}
	return q.revision
}

func (q *fileSearchState) changed() {
	q.changes().Update(func(revision uint64) uint64 { return revision + 1 })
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
	s.fileSearchQuery().Set("")
	s.search.result = contracts.WorkspaceSearchResult{}
	s.search.rows = nil
	s.search.selection().Set(0)
	s.search.changed()
}

// refreshFileSearch is an input event handler, never called while building View.
func (s *State) refreshFileSearch() {
	defer s.search.changed()
	s.cancelFileSearch()
	s.search.result = contracts.WorkspaceSearchResult{}
	s.search.rows = nil
	s.search.collapsed = map[string]bool{}
	s.search.selection().Set(0)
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
			s.search.changed()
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
	s.search.selection().Set(max(0, min(max(0, len(s.search.rows)-1), s.search.selection().Peek())))
	s.search.changed()
}
func (s *State) moveFileSearch(delta int, controls *fileExplorerControls) {
	if len(s.search.rows) == 0 {
		return
	}
	selected := s.search.selection()
	index := max(0, min(len(s.search.rows)-1, selected.Peek()+delta))
	selected.Set(index)
	if scroll := controls.scroll; scroll != nil && scroll.MaxY() > 0 {
		visibleHeight := float32(len(s.search.rows))*fileSearchRowHeight - scroll.MaxY()
		middle := (float32(index)+0.5)*fileSearchRowHeight - visibleHeight/2
		scroll.ScrollTo(0, max(0, middle))
	}
}

func (s *State) activateFileSearch() {
	index := s.search.selection().Peek()
	if index >= len(s.search.rows) {
		return
	}
	file := s.search.rows[index]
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
	if controls.scroll == nil {
		controls.scroll = ui.NewScrollState()
	}
	selected := q.selection()
	list := ui.List(q.rows, func(file contracts.File) string { return file.ID }, func(file contracts.File, row ui.ListRow) {
		depth := strings.Count(strings.Trim(file.Path, "/"), "/")
		// TODO(mygo 1.0): .Padding(8 + 14*float32(depth)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		button := ui.ButtonBase().Label(file.Name).Style(style.Height(fileSearchRowHeight), style.Width(style.Fill), style.Padding(0, 8, 0, 8+14*float32(depth)), style.Gap(4), style.Align(style.Center)).Drag(FileDrag{ID: file.ID, ProjectID: file.ProjectID, Path: file.Path, Directory: file.Kind == "directory"}).OnDragging(s.fileDragHeld).OnClick(func() { selected.Set(row.Index()); s.activateFileSearch() }).ContextMenu(func(menu *ui.Menu) { s.fileContext(file, menu, host) })
		button.Style(style.Background(func() style.Color {
			if row.Index() == selected.Get() {
				return sourceInk(p.Dark, .1)
			}
			return style.Color{}
		}), style.Hover(style.Background(sourceInk(p.Dark, .055))))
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
	})
	list.RowHeight(fileSearchRowHeight).RowLabel(func(file contracts.File) string { return file.Name })
	list.Label(tr("Fuzzy workspace file results")).Style(style.Grow(1), style.Width(style.Fill)).TrackScroll(controls.scroll)
}
