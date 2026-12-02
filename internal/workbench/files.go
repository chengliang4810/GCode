package workbench

import (
	"cmp"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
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

func (s *State) projectFilesStatus(c *ui.Context) {
	if s.sessionFiles.active {
		if s.sessionFiles.loading {
			ui.Text(c, tr(c, "Loading project files…")).Padding(8)
		} else if s.sessionFiles.error != "" {
			s.fileScanError(c.Key("session-files-error:"+s.scopeID), s.sessionFiles.error, s.RefreshFiles)
		}
		return
	}
	for _, project := range s.snapshot.Projects {
		if project.ID != s.ProjectID {
			continue
		}
		switch project.FilesState {
		case contracts.LoadLoading:
			ui.Text(c.Key("project-files-loading:"+project.ID), tr(c, "Loading project files…")).
				Label(tr(c, "Loading project files…")).TextColor(s.palette().Muted).
				Padding(8).FillWidth().FontSize(design.TextSize(c, design.TextBase))
		case contracts.LoadError:
			s.fileScanError(c.Key("project-files-error:"+project.ID), project.FilesError, func() {
				s.command(contracts.Command{Kind: "project.files.refresh", ID: project.ID})
			})
		}
	}
}

func (s *State) fileScanError(c *ui.Context, detail string, retry func()) {
	message := tr(c, "File loading incomplete") + ": " + tr(c, detail)
	ui.Row(c).FillWidth().Padding(8).Gap(6).AlignItems(ui.Start).Children(func() {
		label := ui.Text(c, message).Role(ui.RoleAlert).Label(message).TextColor(s.palette().Muted).
			Grow(1).MinWidth(0).Wrap().MaxLines(3).TruncateMiddle().FontSize(design.TextSize(c, design.TextBase))
		ui.TooltipWhenTruncated(label, label, message)
		s.iconButton(c, "refresh", "Retry", retry)
	})
}
