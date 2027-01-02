package workbench

import (
	"context"
	"strings"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fileSearchState struct {
	source    fileSearchSource
	result    contracts.WorkspaceSearchResult
	selected  *ui.Signal[int]
	revision  *ui.Signal[uint64]
	query     *ui.Signal[string]
	rows      []fileNode
	collapsed map[string]bool
	workspace fileExplorerControls
	dock      fileExplorerControls
	loading   bool
	error     string
	cancel    context.CancelFunc
}

type fileSearchSource struct {
	request     contracts.WorkspaceSearchRequest
	sessionRoot string
	version     uint64
	loading     bool
}

func (s *State) fileSearchSource() fileSearchSource {
	source := fileSearchSource{
		request: contracts.WorkspaceSearchRequest{
			ProjectID: s.ProjectID, Query: s.fileSearch, FileLimit: 200,
			NamesOnly: true, IncludeHidden: s.snapshot.Settings.Files.ShowHidden,
		},
		version: s.projectFilesVersion,
	}
	if s.sessionFiles.active {
		source.sessionRoot = s.sessionFiles.key
		source.version = s.sessionFiles.generation
		source.loading = s.sessionFiles.loading
	}
	return source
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
		s.search.source = fileSearchSource{}
	}
	s.search.loading = false
}

func (s *State) clearFileSearch() {
	s.fileSearch = ""
	s.fileSearchQuery().Set("")
	s.refreshFileSearch()
}

func (s *State) syncFileSearch() {
	if s.fileSearch != "" && s.search.source != s.fileSearchSource() {
		s.refreshFileSearch()
	}
}

func (s *State) refreshFileSearch() {
	source := s.fileSearchSource()
	request := source.request
	q := &s.search
	selected := ""
	if q.source.request.Query == request.Query && q.source.request.ProjectID == request.ProjectID && q.source.sessionRoot == source.sessionRoot {
		if i := q.selection().Peek(); i < len(q.rows) {
			selected = q.rows[i].ID
		}
	} else {
		q.collapsed = nil
		q.selection().Set(0)
	}
	s.cancelFileSearch()
	q.source = source
	q.result = contracts.WorkspaceSearchResult{}
	q.rows = nil
	q.error = ""
	if strings.TrimSpace(request.Query) == "" {
		q.changed()
		return
	}
	session := s.sessionFiles.active
	if source.loading {
		q.loading = true
		q.changed()
		return
	}
	service, ok := s.backend.(contracts.WorkspaceSearchService)
	if !session && !ok {
		q.error = "Workspace search is unavailable"
		q.changed()
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	q.cancel, q.loading = cancel, true
	files := s.sessionFiles.files
	work := func() (contracts.WorkspaceSearchResult, error) {
		if session {
			return searchSessionFiles(ctx, files, request)
		}
		return service.SearchWorkspace(ctx, request)
	}
	finish := func(result contracts.WorkspaceSearchResult, err error) {
		defer cancel()
		if s.closed.Load() || ctx.Err() != nil || source != s.fileSearchSource() {
			return
		}
		q.loading, q.cancel = false, nil
		if err != nil {
			q.error = err.Error()
			q.changed()
			return
		}
		q.result = result
		s.rebuildSearchRows(selected)
	}
	if s.win == nil {
		finish(work())
		return
	}
	q.changed()
	win := s.win
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
		result, err := work()
		if ctx.Err() != nil {
			return
		}
		win.Update(func() { finish(result, err) })
	}()
}

func searchSessionFiles(ctx context.Context, files []contracts.File, request contracts.WorkspaceSearchRequest) (contracts.WorkspaceSearchResult, error) {
	query := strings.ToLower(strings.TrimSpace(request.Query))
	var result contracts.WorkspaceSearchResult
	for i := range files {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		file := &files[i]
		if !visibleFileFor(file, request.ProjectID, request.IncludeHidden) || !strings.Contains(strings.ToLower(file.Path), query) {
			continue
		}
		if len(result.Files) == request.FileLimit {
			result.Truncated = true
			break
		}
		result.Files = append(result.Files, contracts.FileSearchMatch{FileID: file.ID, Path: file.Path, Kind: file.Kind})
	}
	return result, nil
}

func (s *State) rebuildSearchRows(selected string) {
	q := &s.search
	defer q.changed()
	q.rows = nil
	if len(q.result.Files) == 0 {
		q.selection().Set(0)
		return
	}
	s.filesIn("")
	files := s.explorerFiles()
	if s.fileByID == nil {
		count := 0
		for _, nodes := range s.fileChildrenIndex {
			count += len(nodes)
		}
		s.fileByID = make(map[string]int, count)
		for _, nodes := range s.fileChildrenIndex {
			for _, node := range nodes {
				s.fileByID[node.ID] = node.index
			}
		}
	}
	included := make(map[string]bool, len(q.result.Files))
	for _, found := range q.result.Files {
		id := found.FileID
		for id != "" && !included[id] {
			index, ok := s.fileByID[id]
			if !ok {
				break
			}
			included[id] = true
			id = files[index].ParentID
		}
	}
	q.rows = make([]fileNode, 0, len(included))
	index := -1
	var walk func(string)
	walk = func(parent string) {
		for _, node := range s.fileChildrenIndex[parent] {
			if !included[node.ID] {
				continue
			}
			if node.ID == selected {
				index = len(q.rows)
			}
			q.rows = append(q.rows, node)
			if files[node.index].Kind == "directory" && !q.collapsed[node.ID] {
				walk(node.ID)
			}
		}
	}
	walk("")
	if index < 0 {
		index = max(0, min(len(q.rows)-1, q.selection().Peek()))
	}
	q.selection().Set(index)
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
	file := s.explorerFiles()[s.search.rows[index].index]
	if file.Kind == "directory" {
		if s.search.collapsed == nil {
			s.search.collapsed = make(map[string]bool)
		}
		s.search.collapsed[file.ID] = !s.search.collapsed[file.ID]
		s.rebuildSearchRows(file.ID)
		return
	}
	s.openExplorerFile(file)
}
func (s *State) fileSearchResults(host string, controls *fileExplorerControls) {
	p := s.palette()
	q := &s.search
	if len(q.rows) == 0 {
		label := "No files found."
		if q.loading {
			label = "Searching…"
		} else if q.error != "" {
			label = q.error
		} else if q.result.Truncated {
			label = "Search reached its limit; narrow the query."
		}
		ui.Text(tr(label)).Style(style.Padding(20, 10), style.TextColor(p.Faint), style.FontSize(design.TextSize(design.TextBase)))
		return
	}
	if q.result.Truncated {
		ui.Text(tr("Search reached its limit; narrow the query.")).Style(style.Padding(5, 10), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(p.Muted))
	}
	if controls.scroll == nil {
		controls.scroll = ui.NewScrollState()
	}
	selected := q.selection()
	chosen := ui.NewSet[string]()
	files, nodes := s.explorerFiles(), q.rows
	list := ui.List(nodes, func(node fileNode) string { return node.ID }, func(node fileNode, row ui.ListRow) {
		file := files[node.index]
		depth := strings.Count(strings.Trim(file.Path, "/"), "/")
		button := row.Element().Label(file.Name).Style(style.Direction(style.Horizontal), style.Height(fileSearchRowHeight), style.Width(style.Fill), style.Padding(0, 8, 0, 8+14*float32(depth)), style.Gap(4), style.Align(style.Center)).DragLook(designsystem.DragLift()).OnDragging(s.fileDragHeld).OnClick(func() {
			if ui.Current().Modifiers()&(ui.Cmd|ui.Shift) != 0 {
				return
			}
			selected.Set(row.Index())
			s.activateFileSearch()
		}).ContextMenu(func(menu *ui.Menu) { s.fileContext(file, menu, host) })
		button.Style(style.Background(func() style.Color {
			if chosen.Has(file.ID) || chosen.Len() == 0 && row.Index() == selected.Get() {
				return sourceInk(p.Dark, .1)
			}
			return style.Color{}
		}), style.Hover(style.Background(sourceInk(p.Dark, .055))))
		button.Children(func() {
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
			ui.Text(file.Name).Style(style.SingleLine(true), style.MinWidth(0), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(p.Muted))
		})
	})
	list.SelectMany(chosen).DragRows(func(rows []int) any {
		selection := make([]contracts.File, 0, len(rows))
		for _, i := range rows {
			selection = append(selection, files[nodes[i].index])
		}
		return selectedFiles(selection)
	}).RowHeight(fileSearchRowHeight).RowLabel(func(node fileNode) string { return files[node.index].Name })
	list.Label(tr("Fuzzy workspace file results")).Style(style.Grow(1), style.Width(style.Fill)).TrackScroll(controls.scroll)
}
