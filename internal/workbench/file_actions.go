package workbench

import (
	"path"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (s *State) fileContext(f contracts.File, m *ui.Menu, host string) {
	designsystem.Menu(m)
	c := ui.Current()
	if f.Kind != "directory" {
		m.Item(tr("Open")).OnClick(func() { s.openExplorerFile(f) })
	}
	if s.OnLinkConfig != nil {
		config := s.OnLinkConfig(s.scopeID, "")
		if config.Resolve != nil && config.Reveal != nil {
			if destination, ok := config.Resolve(f.Path); ok && destination.Local {
				m.Item(tr("Show in folder")).OnClick(func() {
					config.Reveal(f.Path)
				})
			}
		}
	}
	m.Item(tr("Copy path")).OnClick(func() {
		c.WriteClipboard(f.Path)
	})
	if s.sessionFiles.active {
		return
	}
	m.Separator()
	if f.Kind == "directory" {
		m.Item(tr("New file…")).OnClick(func() {
			s.requestFileAction("create", f.ID, host)
		})
		m.Item(tr("New folder…")).OnClick(func() {
			s.requestFileAction("mkdir", f.ID, host)
		})
	}
	m.Item(tr("Rename…")).Disabled(f.ReadOnly).OnClick(func() {
		s.requestFileAction("rename", f.ID, host)
	})
	m.Item(tr("Delete…")).Disabled(f.ReadOnly).OnClick(func() {
		s.requestFileAction("delete", f.ID, host)
	})
}

func (s *State) requestFileAction(kind, id, host string) {
	s.fileActionHost.Set(host)
	s.fileAction = kind
	s.fileActionID = id
	s.fileActionName.Set("")
	s.fileActionPending.Set(nil)
	s.fileActionError.Set("")
	if kind == "rename" {
		for _, f := range s.snapshot.Files {
			if f.ID == id {
				s.fileActionName.Set(f.Name)
				break
			}
		}
	}
	s.fileActionOpen.Set(true)
}

func (s *State) performFileAction() {
	if s.fileActionPending.Peek() != nil || s.closed.Load() {
		return
	}
	command := contracts.ChangeFile{ID: s.fileActionID, ProjectID: s.ProjectID}
	switch s.fileAction {
	case "rename":
		command.Action = contracts.FileRename
		command.Name = strings.TrimSpace(s.fileActionName.Peek())
	case "delete":
		command.Action = contracts.FileDelete
	case "create", "mkdir":
		base := ""
		for _, f := range s.snapshot.Files {
			if f.ID == s.fileActionID && f.Kind == "directory" {
				base = f.Path
				command.ProjectID = f.ProjectID
				break
			}
		}
		if s.fileActionID != "" && base == "" {
			s.fileActionError.Set(s.t("This file no longer exists."))
			return
		}
		command.Action = contracts.FileCreate
		command.Path = path.Join(base, strings.TrimSpace(s.fileActionName.Peek()))
		command.Enabled = s.fileAction == "mkdir"
	default:
		return
	}
	if s.fileAction != "delete" && strings.TrimSpace(s.fileActionName.Peek()) == "" {
		return
	}
	s.fileActionPending.Set(&command)
	s.fileActionError.Set("")
	s.commandWithResult(command, func(err error) bool { return s.finishFileAction(&command, err) })
}

func (s *State) finishFileAction(command *contracts.ChangeFile, err error) bool {
	if s.fileActionPending.Peek() != command {
		return false
	}
	s.fileActionPending.Set(nil)
	if !s.fileActionOpen.Peek() {
		return false
	}
	if err == nil {
		s.fileActionOpen.Set(false)
	} else {
		s.fileActionError.Set(err.Error())
	}
	return true
}

func (s *State) fileActionDialog() {
	p := s.palette()
	designsystem.Dialog(s.fileActionOpen, p, func(panel ui.Element) {
		panel.Style(style.Width(400), style.Padding(24))
		title, button := "New file", "Create"
		switch s.fileAction {
		case "rename":
			title = "Rename"
			button = "Rename"
		case "delete":
			title = "Delete"
		case "mkdir":
			title = "New folder"
		}
		ui.Text(tr(title)).Style(style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(600), style.Margin(0, 0, 16, 0))
		if s.fileAction == "delete" {
			name := s.fileActionID
			for _, f := range s.snapshot.Files {
				if f.ID == s.fileActionID && f.Kind == "directory" {
					name = f.Name
					break
				}
			}
			ui.Text(tr("Delete ") + name + "?").Style(style.Margin(0, 0, 8, 0))
			ui.Text(tr("This action cannot be undone.")).Style(style.TextColor(p.Muted), style.Margin(0, 0, 16, 0))
		} else {
			ui.TextInputBase(s.fileActionName).Placeholder(tr("Name")).OnSubmit(s.performFileAction).Label(tr("Name")).AutoFocus().Style(style.Padding(10, 12), style.Radius(6), style.Background(p.Input))
		}
		ui.Show(func() bool { return s.fileActionError.Get() != "" }, func() {
			ui.Text(s.fileActionError).Role(ui.RoleAlert).Style(style.Width(style.Fill), style.Margin(8, 0, 0, 0), style.TextColor(p.Readable(p.Danger)))
		})
		pending := func() bool { return s.fileActionPending.Get() != nil }
		ui.Row().Style(style.Gap(8), style.Margin(16, 0, 0, 0), style.Justify(style.End)).Children(func() {
			ui.DynamicOn(pending, func(submitted bool) {
				dismiss := "Cancel"
				if submitted {
					dismiss = "Close"
				}
				designsystem.TextButton(tr(dismiss), designsystem.ButtonPlain).OnClick(func() { s.fileActionOpen.Set(false) })
			})
			if s.fileAction == "delete" {
				designsystem.TextButton(tr("Delete"), designsystem.ButtonDanger).Key("file-delete-confirm").Disabled(pending).OnClick(s.performFileAction)
				return
			}
			designsystem.TextButton(tr(button), designsystem.ButtonPrimary).Disabled(func() bool {
				return pending() || strings.TrimSpace(s.fileActionName.Get()) == ""
			}).OnClick(s.performFileAction)
		})
	})
}
