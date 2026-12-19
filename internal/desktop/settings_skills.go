package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type markdownResource struct {
	key, shortcut, description, path string
}

func (a *App) skillSettings() {
	search := a.capabilityToolbar("Skills", "", nil)
	a.resourceDirectories(contracts.ToggleSkillRoot, search)
	a.markdownResources(search, "No skills", func(show func(markdownResource)) {
		for _, item := range a.state.UserResources.Skills {
			show(markdownResource{"skill-" + item.ID, "/skill:" + item.Name, item.Description, item.Path})
		}
	})
}

func (a *App) commandSettings() {
	search := a.capabilityToolbar("Commands", "", nil)
	a.markdownResources(search, "No prompt templates", func(show func(markdownResource)) {
		for _, item := range a.state.UserResources.Commands {
			show(markdownResource{"template-" + item.ID, "/" + item.Name, item.Description, item.Path})
		}
	})
}

func (a *App) markdownResources(search func() string, empty string, items func(func(markdownResource))) {
	visible := ui.NewSignal(false)
	var selected markdownResource
	ui.Dynamic(func() {
		a.transcriptUpdates().Get()
		query := search()
		found := false
		items(func(item markdownResource) {
			if !matchesResource(query, item.shortcut, item.description, item.path) {
				return
			}
			found = true
			designsystem.ResourceListRow(a.palette.Border).Key(item.key).Children(func() {
				designsystem.RowButton().Key("details").Label(tr("View")+" "+item.shortcut).
					Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
					selected = item
					visible.Set(true)
				}).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						ui.Text(item.shortcut).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(500)).TooltipTruncated()
						detail := item.description
						if detail == "" {
							detail = item.path
						}
						ui.Text(detail).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(a.palette.Muted)).TooltipTruncated()
					})
				})
			})
		})
		if !found {
			ui.Text(tr(empty)).Style(s.TextColor(a.palette.Muted))
		}
	})
	a.drawSettingsDialogContent("resource-file-dialog", func() string { return selected.shortcut }, visible, 600,
		func() bool { return false }, func() string { return "" }, func() {
			if selected.description != "" {
				ui.Text(selected.description).Style(s.Width(s.Fill)).Selectable()
			}
			ui.Text(selected.path).Key("resource-file-path").Style(s.Width(s.Fill), s.TextColor(a.palette.Muted)).Selectable()
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.End), s.Gap(8)).Children(func() {
				services := ui.Current()
				textButton(tr("Copy path")).Key("resource-copy").OnClick(func() { services.WriteClipboard(selected.path) })
				if a.localResourceHost() {
					primaryButton(tr("Open file")).Key("resource-open").OnClick(func() { a.openResourceFile(selected.path) })
				}
			})
		})
}

func (a *App) localResourceHost() bool {
	return a.state.Runtime == nil || !a.state.Runtime.Remote
}

func (a *App) openResourceFile(path string) {
	if !a.localResourceHost() {
		return
	}
	invalid := tr("Select a Markdown file")
	a.backgroundTask(func() func() {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			info, statErr := os.Stat(resolved)
			switch {
			case statErr != nil:
				err = statErr
			case !filepath.IsAbs(resolved) || !strings.EqualFold(filepath.Ext(resolved), ".md") || !info.Mode().IsRegular():
				err = errors.New(invalid)
			default:
				err = mygo.Shell.OpenPath(resolved)
			}
		}
		return func() {
			if err != nil {
				a.setError(err.Error())
			}
		}
	})
}

func (a *App) resourceDirectories(action contracts.EditResourceAction, search func() string) {
	var key, heading, add, consent string
	var paths func() []string
	switch action {
	case contracts.ToggleSkillRoot:
		key = "skill-roots"
		heading, add = "Skill directories", "Add skill directory"
		paths = func() []string { return a.state.UserResources.SkillRoots }
	case contracts.ToggleHookRoot:
		key = "hook-roots"
		heading, add = "Trusted hook directories", "Trust hook directory"
		consent = "Allow this directory’s hooks to run commands on the host."
		paths = func() []string { return a.state.UserResources.HookRoots }
	case contracts.ToggleMCPProject:
		key = "mcp-projects"
		heading, add = "Trusted MCP projects", "Trust MCP project"
		consent = "Allow .gcode/mcp.json in this project to start programs and connect to servers."
		paths = func() []string { return a.state.UserResources.TrustedMCPProjects }
	}
	state := &a.capabilityUI
	open := resourceEditorVisibility(&state.directoryOpen)
	path := ui.NewSignal("")
	trusted := ui.NewSignal(false)
	var generation uint64
	busy := func() bool {
		state.editorChanges().Get()
		return state.editorPending != nil
	}
	ui.Row().Key(key+"-heading").Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(tr(heading)).Style(s.Grow(1), s.FontWeight(500)).Role(ui.RoleHeading)
		textButton(tr(add)).Key(key + "-add").Disabled(busy).OnClick(func() {
			generation++
			path.Set("")
			if action == contracts.ToggleMCPProject {
				for _, project := range a.state.Projects {
					if project.ID == a.projectID {
						path.Set(project.Path)
						break
					}
				}
			}
			trusted.Set(false)
			state.setEditorError("")
			open.Set(true)
		})
	})
	ui.Dynamic(func() {
		a.transcriptUpdates().Get()
		query := search()
		for _, directory := range paths() {
			if !matchesResource(query, directory) {
				continue
			}
			designsystem.ResourceListRow(a.palette.Border).Key(key + "-" + directory).Children(func() {
				ui.Text(directory).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")).TooltipTruncated()
				iconButton("trash-bin-minimalistic", tr("Remove")+" "+directory).Key("remove-directory").
					OnClick(func() {
						a.confirmSettingsRemoval(directory, func() {
							a.dispatch(contracts.EditResource{Action: action, Path: directory, ProjectID: a.projectID, SessionID: a.sessionID})
						})
					})
			})
		}
	})
	ui.Watch(open.Get, func(visible, _ bool) {
		if !visible && state.editorPending != nil && state.editorPending.Action == action {
			open.Set(true)
		}
	})
	errorText := func() string {
		state.editorChanges().Get()
		return state.editorError
	}
	disabled := func() bool {
		return busy() || strings.TrimSpace(path.Get()) == "" || (consent != "" && !trusted.Get())
	}
	a.drawSettingsDialogContent("resource-directory-dialog", func() string { return tr(add) }, open, 600, busy, errorText, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Disabled(busy).Children(func() {
			input := designsystem.TextInputSignal(path).Placeholder(tr("Absolute directory path"))
			input.OnChange(func() { trusted.Set(false) })
			input.Element.Key("resource-directory-path").Style(s.Grow(1), s.MinWidth(0)).Label(tr("Directory path"))
			if a.localResourceHost() {
				iconButton("folder", tr("Browse")).Key("resource-directory-browse").OnClick(func() {
					at := generation
					a.browseResourceDirectory(func(value string, err error) {
						if at != generation || !open.Peek() || state.editorPending != nil {
							return
						}
						if err != nil {
							state.setEditorError(err.Error())
							return
						}
						trusted.Set(false)
						path.Set(value)
						state.setEditorError("")
					})
				})
			}
		})
		if consent != "" {
			designsystem.CheckboxSignal(trusted, tr(consent)).Key("resource-directory-consent").Disabled(busy)
		}
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.End), s.Gap(8)).Children(func() {
			textButton(tr("Cancel")).Key("directory-cancel").Disabled(busy).OnClick(func() { open.Set(false) })
			primaryButton(tr("Save")).Key("directory-save").Disabled(disabled).OnClick(func() {
				if !disabled() {
					a.saveResourceEditor(contracts.EditResource{Action: action, Path: strings.TrimSpace(path.Peek()), Enabled: true, ProjectID: a.projectID, SessionID: a.sessionID})
				}
			})
		})
	})
}

func (a *App) browseResourceDirectory(done func(string, error)) {
	window := a.win
	if window == nil || !a.localResourceHost() {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Directory: true})
		window.Update(func() {
			if a.closed || !a.localResourceHost() {
				return
			}
			if err != nil {
				done("", err)
			} else if len(paths) > 0 {
				done(paths[0], nil)
			}
		})
	}()
}
