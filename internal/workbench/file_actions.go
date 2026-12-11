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
	c := ui.Current()
	// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
	if f.Kind != "directory" && m.Item(tr("Open")).Chosen() {
		s.openExplorerFile(f)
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
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		c.Services().WriteClipboard(f.Path)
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
	s.fileActionHost = host
	s.fileAction = kind
	s.fileActionID = id
	s.fileActionName = ""
	s.fileActionPending, s.fileActionError = nil, ""
	s.fileActionOpen = true
	if kind == "rename" {
		for _, f := range s.snapshot.Files {
			if f.ID == id {
				s.fileActionName = f.Name
				break
			}
		}
	}
}

func (s *State) performFileAction() {
	if s.fileActionPending != nil || s.closed.Load() {
		return
	}
	command := contracts.Command{ID: s.fileActionID, ProjectID: s.ProjectID}
	switch s.fileAction {
	case "rename":
		command.Kind = "file.rename"
		command.Name = strings.TrimSpace(s.fileActionName)
	case "delete":
		command.Kind = "file.delete"
	case "create", "mkdir":
		base := ""
		for _, f := range s.snapshot.Files {
			if f.ID == s.fileActionID {
				base = f.Path
				command.ProjectID = f.ProjectID
				break
			}
		}
		command.Kind = "file.create"
		command.Path = path.Join(base, strings.TrimSpace(s.fileActionName))
		command.Enabled = s.fileAction == "mkdir"
	default:
		return
	}
	if s.fileAction != "delete" && strings.TrimSpace(s.fileActionName) == "" {
		return
	}
	s.fileActionPending, s.fileActionError = &command, ""
	s.commandWithResult(command, func(err error) bool { return s.finishFileAction(&command, err) })
}

func (s *State) finishFileAction(command *contracts.Command, err error) bool {
	if s.fileActionPending != command {
		return false
	}
	s.fileActionPending = nil
	if !s.fileActionOpen {
		return false
	}
	if err == nil {
		s.fileActionOpen = false
	} else {
		s.fileActionError = err.Error()
	}
	return true
}

func (s *State) fileActionDialog() {
	p := s.palette()
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep s.fileActionOpen in a *ui.Signal and pass it
	ui.DialogBase(&s.fileActionOpen, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(style.RGBA(0, 0, 0, .4))
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(400).Padding(24).Radius(12).Background(p.Dialog).Border(1, p.Border)
		title, button := "New file", "Create"
		switch s.fileAction {
		case "rename":
			title = "Rename"
			button = "Rename"
		case "delete":
			title = "Delete"
			button = "Delete"
		case "mkdir":
			title = "New folder"
		}
		ui.Text(tr(title)).Style(style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(600), style.Margin(0, 0, 16, 0))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.fileAction == "delete" {
			name := s.fileActionID
			for _, f := range s.snapshot.Files {
				if f.ID == s.fileActionID {
					name = f.Name
					break
				}
			}
			ui.Text(tr("Delete ") + name + "?").Style(style.Margin(0, 0, 8, 0))
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("This action cannot be undone.")).Style(style.TextColor(p.Muted), style.Margin(0, 0, 16, 0))
		} else {
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep s.fileActionName in a *ui.Signal and pass it
			// TODO(mygo 1.0): .Background(p.Input) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.TextInputBase(&s.fileActionName).Placeholder(tr("Name")).OnSubmit(s.performFileAction).Label(tr("Name")).AutoFocus().Style(style.Padding(10, 12), style.Radius(6), style.Background(p.Input))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.fileActionError != "" {
			// TODO(mygo 1.0): .TextColor(p.Readable(p.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(s.fileActionError).Style(style.Width(style.Fill), style.Margin(8, 0, 0, 0), style.TextColor(p.Readable(p.Danger)))
		}
		pending := s.fileActionPending != nil
		dismiss := "Cancel"
		if pending {
			dismiss = "Close"
		}
		ui.Row().Style(style.Gap(8), style.Margin(16, 0, 0, 0), style.Justify(style.End)).Children(func() {
			designsystem.TextButton(tr(dismiss), designsystem.ButtonPlain).OnClick(func() { s.fileActionOpen = false })
			designsystem.TextButton(tr(button), designsystem.ButtonPrimary).Disabled(pending || s.fileAction != "delete" && strings.TrimSpace(s.fileActionName) == "").OnClick(s.performFileAction)
		})
	})
}
