package desktop

import (
	"crypto/rand"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) openPluginSourceAdd() {
	s := &a.capabilityUI.plugins
	s.sourceEpoch++
	s.source = contracts.PluginMarketplaceInput{}
	s.sourcePending, s.sourceError = "", ""
	s.sourcesOpen, s.sourceOpen = true, true
}

func (a *App) addPluginMarketplace() {
	s := &a.capabilityUI.plugins
	if !s.sourcesOpen || !s.sourceOpen || s.sourcePending != "" || strings.TrimSpace(s.source.Source) == "" {
		return
	}
	s.sourcePending, s.sourceError = "marketplace-"+rand.Text(), ""
	input := contracts.PluginMarketplaceInput{Source: strings.TrimSpace(s.source.Source)}
	a.dispatch(contracts.Command{
		Kind: "plugins.source.save", RequestID: s.sourcePending,
		Plugin: &contracts.PluginInput{Marketplace: &input},
	})
}

func (a *App) pluginSourceCommandFinished(command contracts.Command, err error) {
	s := &a.capabilityUI.plugins
	if err != nil && command.Kind == "plugins.source.save" && s.sourcePending != "" && command.RequestID == s.sourcePending {
		s.sourcePending, s.sourceError = "", err.Error()
	}
}

func (a *App) syncPluginSourceOperation() {
	s := &a.capabilityUI.plugins
	if s.sourcePending == "" {
		return
	}
	for _, operation := range a.state.Plugins.Operations {
		if operation.ID != s.sourcePending || operation.State == "running" {
			continue
		}
		s.sourcePending = ""
		if operation.State == "failed" {
			s.sourceError = operation.Error
			return
		}
		s.sourcesOpen, s.sourceOpen = false, false
		s.source = contracts.PluginMarketplaceInput{}
		s.sourceError = ""
		return
	}
}

func (a *App) pluginSourceAddForm() {
	c := ui.Current()
	s := &a.capabilityUI.plugins
	busy := s.sourcePending != ""
	remote := a.state.Runtime != nil && a.state.Runtime.Remote
	drop := ui.Column().Key("plugin-source-drop").Style(style.Width(style.Fill), style.Gap(16)).
		Label(tr("Marketplace source drop area")).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.TextInput(c.Key("plugin-source-location"), &s.source.Source).
			FillWidth().AutoFocus().Disabled(busy).
			Label(tr("Marketplace source")).
			Placeholder(tr("GitHub repository, Git URL, file or directory")).
			OnSubmit(a.addPluginMarketplace)
		hint := "Drop a file or folder, or choose a directory."
		if remote {
			hint = "Marketplace paths are on the remote host."
		}
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(hint)).Style(style.TextColor(a.palette.Muted), style.FontSize(design.TextSize(design.TextBase)))
	})
	if !remote && !busy {
		// TODO(mygo 1.0): DroppedFiles() is gone: use .OnFileDrop(func(files []string) { … })
		if paths := drop.DroppedFiles(); len(paths) > 0 {
			if len(paths) == 1 {
				s.source.Source, s.sourceError = paths[0], ""
			} else {
				s.sourceError = tr("Add one marketplace at a time.")
			}
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.sourceError != "" {
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(s.sourceError).Key("plugin-source-error").Style(style.Width(style.Fill), style.TextColor(a.palette.Readable(a.palette.Danger))).Selectable()
	}
	ui.Row().Key("plugin-source-add-actions").Style(style.Width(style.Fill), style.Wrap(true), style.Justify(style.End), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
		buttonWithIcon(tr("Choose directory"), "folder", designsystem.ButtonSecondary).
			Disabled(remote || busy).OnClick(a.choosePluginMarketplaceDirectory)
		label := "Add plugin marketplace"
		if busy {
			label = "Adding marketplace…"
		}
		// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
		buttonWithIcon(tr(label), "plus", designsystem.ButtonPrimary).
			Disabled(busy || strings.TrimSpace(s.source.Source) == "").OnClick(a.addPluginMarketplace)
	})
}

func (a *App) choosePluginMarketplaceDirectory() {
	s := &a.capabilityUI.plugins
	if a.win == nil || !s.sourcesOpen || !s.sourceOpen || s.source.ID != "" || s.sourcePending != "" ||
		(a.state.Runtime != nil && a.state.Runtime.Remote) {
		return
	}
	window, epoch, title := a.win, s.sourceEpoch, a.t("Choose directory")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Directory: true, Title: title})
		window.Update(func() {
			current := &a.capabilityUI.plugins
			if a.closed || !current.sourcesOpen || !current.sourceOpen || current.source.ID != "" ||
				current.sourceEpoch != epoch || current.sourcePending != "" {
				return
			}
			if err != nil {
				current.sourceError = err.Error()
			} else if len(paths) > 0 {
				current.source.Source, current.sourceError = paths[0], ""
			}
		})
	}()
}
