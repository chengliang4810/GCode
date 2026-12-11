package workbench

import (
	"cmp"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (s *State) codeFont() ui.Font {
	a := s.snapshot.Settings.Appearance
	size := float32(a.CodeFontSize)
	if size <= 0 {
		size = design.CodeFontSize
	}
	return ui.Font{Family: design.MonoFont(a.CodeFont), Size: size}
}

func (s *State) visibleFile(file contracts.File) bool {
	return visibleFileFor(file, s.ProjectID, s.snapshot.Settings.Files.ShowHidden)
}

func visibleFileFor(file contracts.File, projectID string, showHidden bool) bool {
	if file.ProjectID != projectID {
		return false
	}
	if !showHidden {
		for _, part := range strings.Split(strings.ReplaceAll(file.Path, "\\", "/"), "/") {
			if strings.HasPrefix(part, ".") && part != "." && part != ".." {
				return false
			}
		}
	}
	return true
}

func (s *State) filesIn(parent string) []contracts.File {
	if s.fileChildrenIndex == nil || s.fileIndexProject != s.ProjectID || s.fileIndexHidden != s.snapshot.Settings.Files.ShowHidden {
		s.fileChildrenIndex = make(map[string][]contracts.File)
		s.fileByID = make(map[string]int)
		s.fileIndexProject = s.ProjectID
		s.fileIndexHidden = s.snapshot.Settings.Files.ShowHidden
		for i, file := range s.explorerFiles() {
			if s.visibleFile(file) {
				s.fileByID[file.ID] = i
				s.fileChildrenIndex[file.ParentID] = append(s.fileChildrenIndex[file.ParentID], file)
			}
		}
		for _, files := range s.fileChildrenIndex {
			slices.SortStableFunc(files, func(a, b contracts.File) int {
				if a.Kind == "directory" && b.Kind != "directory" {
					return -1
				}
				if a.Kind != "directory" && b.Kind == "directory" {
					return 1
				}
				return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
			})
		}
	}
	return s.fileChildrenIndex[parent]
}

func (s *State) projectFilesStatus() {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.sessionFiles.active {
		if s.sessionFiles.loading {
			ui.Text(tr("Loading project files…")).Style(style.Padding(8))
		} else if s.sessionFiles.error != "" {
			// TODO(mygo 1.0): fileScanError no longer takes a context: give the key to the element it makes with .Key
			s.fileScanError(s.sessionFiles.error, s.RefreshFiles)
		}
		return
	}
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, project := range s.snapshot.Projects {
		if project.ID != s.ProjectID {
			continue
		}
		switch project.FilesState {
		case contracts.LoadLoading:
			// TODO(mygo 1.0): .TextColor(s.palette().Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Loading project files…")).Key("project-files-loading:"+project.ID).
				Label(tr("Loading project files…")).Style(style.TextColor(s.palette().Muted), style.Padding(8), style.Width(style.Fill), style.FontSize(design.TextSize(design.TextBase)))
		case contracts.LoadError:
			// TODO(mygo 1.0): fileScanError no longer takes a context: give the key to the element it makes with .Key
			s.fileScanError(project.FilesError, func() {
				s.command(contracts.Command{Kind: "project.files.refresh", ID: project.ID})
			})
		}
	}
}

func (s *State) fileScanError(detail string, retry func()) {
	message := tr("File loading incomplete") + ": " + tr(detail)
	ui.Row().Style(style.Width(style.Fill), style.Padding(8), style.Gap(6), style.Align(style.Start)).Children(func() {
		// TODO(mygo 1.0): .TextColor(s.palette().Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		label := ui.Text(message).Role(ui.RoleAlert).Label(message).Style(style.TextColor(s.palette().Muted), style.Grow(1), style.MinWidth(0), style.MaxLines(3), style.FontSize(design.TextSize(design.TextBase))).TruncateMiddle()
		// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
		ui.TooltipWhenTruncated(label, label, message)
		s.iconButton("refresh", "Retry", retry)
	})
}
