package workbench

import (
	"cmp"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (s *State) codeFont() editor.Font {
	a := s.snapshot.Settings.Appearance
	size := float32(a.CodeFontSize)
	if size <= 0 {
		size = design.CodeFontSize
	}
	return editor.Font{Family: design.MonoFont(a.CodeFont), Size: size}
}

func visibleFileFor(file *contracts.File, projectID string, showHidden bool) bool {
	if file.ProjectID != projectID {
		return false
	}
	if showHidden {
		return true
	}
	for part := range strings.FieldsFuncSeq(file.Path, func(r rune) bool { return r == '/' || r == '\\' }) {
		if strings.HasPrefix(part, ".") && part != "." && part != ".." {
			return false
		}
	}
	return true
}

type fileNode struct {
	ID    string
	index int
}

func sameFileList(a, b []contracts.File) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0] || slices.Equal(a, b)
}

func (s *State) invalidateFileIndex() {
	s.fileChildrenIndex, s.fileByID = nil, nil
	s.fileIndexProject = s.ProjectID
	s.fileIndexHidden = s.snapshot.Settings.Files.ShowHidden
}

func (s *State) filesIn(parent string) []fileNode {
	hidden := s.snapshot.Settings.Files.ShowHidden
	if s.fileChildrenIndex != nil && s.fileIndexProject == s.ProjectID && s.fileIndexHidden == hidden {
		return s.fileChildrenIndex[parent]
	}
	s.invalidateFileIndex()
	s.fileChildrenIndex = make(map[string][]fileNode)
	files := s.explorerFiles()
	names := make([]string, len(files))
	for i := range files {
		file := &files[i]
		if !visibleFileFor(file, s.ProjectID, hidden) {
			continue
		}
		names[i] = strings.ToLower(file.Name)
		s.fileChildrenIndex[file.ParentID] = append(s.fileChildrenIndex[file.ParentID], fileNode{ID: file.ID, index: i})
	}
	compare := func(a, b fileNode) int {
		left, right := files[a.index].Kind == "directory", files[b.index].Kind == "directory"
		if left && !right {
			return -1
		}
		if right && !left {
			return 1
		}
		return cmp.Compare(names[a.index], names[b.index])
	}
	for _, nodes := range s.fileChildrenIndex {
		slices.SortStableFunc(nodes, compare)
	}
	return s.fileChildrenIndex[parent]
}

type projectFileScan struct {
	id, errorText string
	state         contracts.LoadStatus
}

func (s *State) projectFileScan() projectFileScan {
	for _, project := range s.snapshot.Projects {
		if project.ID == s.ProjectID {
			return projectFileScan{id: project.ID, state: project.FilesState, errorText: project.FilesError}
		}
	}
	return projectFileScan{}
}

func (s *State) projectFilesStatus() {
	if s.sessionFiles.active {
		if s.sessionFiles.loading {
			ui.Text(tr("Loading project files…")).Style(style.Padding(8))
		} else if s.sessionFiles.error != "" {
			s.fileScanError(s.sessionFiles.error, s.RefreshFiles)
		}
		return
	}
	project := s.projectFileScan()
	switch project.state {
	case contracts.LoadLoading:
		ui.Text(tr("Loading project files…")).Key("project-files-loading:"+project.id).
			Label(tr("Loading project files…")).Style(style.TextColor(s.palette().Muted), style.Padding(8), style.Width(style.Fill), style.FontSize(design.TextSize(design.TextBase)))
	case contracts.LoadError:
		s.fileScanError(project.errorText, func() {
			s.command(contracts.RefreshProjectFiles{ID: project.id})
		})
	}
}

func (s *State) fileScanError(detail string, retry func()) {
	message := tr("File loading incomplete") + ": " + tr(detail)
	ui.Row().Style(style.Width(style.Fill), style.Padding(8), style.Gap(6), style.Align(style.Start)).Children(func() {
		label := ui.Text(message).Role(ui.RoleAlert).Label(message).Style(style.TextColor(s.palette().Muted), style.Grow(1), style.MinWidth(0), style.MaxLines(3), style.FontSize(design.TextSize(design.TextBase))).TruncateMiddle()
		label.TooltipTruncated()
		s.iconButton("refresh", "Retry", retry)
	})
}
