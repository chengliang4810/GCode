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
	s.sourceOpen = true
	s.showSources(true)
	s.refreshSource()
}

func (a *App) addPluginMarketplace() {
	s := &a.capabilityUI.plugins
	if !s.sourcesOpen || !s.sourceOpen || s.sourcePending != "" || strings.TrimSpace(s.source.Source) == "" {
		return
	}
	s.sourcePending, s.sourceError = "marketplace-"+rand.Text(), ""
	s.refreshSource()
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
		s.refreshSource()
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
		defer s.refreshSource()
		s.sourcePending = ""
		if operation.State == "failed" {
			s.sourceError = operation.Error
			return
		}
		s.showSources(false)
		s.sourceOpen = false
		s.source = contracts.PluginMarketplaceInput{}
		s.sourceError = ""
		return
	}
}

func (a *App) pluginSourceAddForm() {
	ui.DynamicOn(func() bool {
		a.transcriptUpdates().Get()
		return a.state.Runtime != nil && a.state.Runtime.Remote
	}, a.pluginSourceAddFields)
}

func (a *App) pluginSourceAddFields(remote bool) {
	s := &a.capabilityUI.plugins
	source := ui.NewSignal(s.source.Source)
	busy := func() bool { s.sourceRevision.Get(); return s.sourcePending != "" }
	ui.Watch(s.sourceRevision.Get, func(_, _ uint64) { source.Set(s.source.Source) })
	drop := ui.Column().Key("plugin-source-drop").Style(style.Width(style.Fill), style.Gap(16)).
		Label(tr("Marketplace source drop area")).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		input := designsystem.TextInputSignal(source).Placeholder(tr("GitHub repository, Git URL, file or directory")).
			OnChange(func() { s.source.Source = source.Peek() }).OnSubmit(a.addPluginMarketplace)
		input.Element.Key("plugin-source-location").Style(style.Width(style.Fill)).AutoFocus().Disabled(busy).Label(tr("Marketplace source"))
		hint := "Drop a file or folder, or choose a directory."
		if remote {
			hint = "Marketplace paths are on the remote host."
		}
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(hint)).Style(style.TextColor(a.palette.Muted), style.FontSize(design.TextSize(design.TextBase)))
	})
	if !remote {
		drop.OnFileDrop(func(paths []string) {
			if s.sourcePending != "" || len(paths) == 0 || a.state.Runtime != nil && a.state.Runtime.Remote {
				return
			}
			if len(paths) == 1 {
				s.source.Source, s.sourceError = paths[0], ""
				s.refreshSource()
			} else {
				s.sourceError = tr("Add one marketplace at a time.")
				s.refreshSource()
			}
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	ui.Dynamic(func() {
		s.sourceRevision.Get()
		if s.sourceError != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(s.sourceError).Key("plugin-source-error").Style(style.Width(style.Fill), style.TextColor(a.palette.Readable(a.palette.Danger))).Selectable()
		}
	})
	ui.Row().Key("plugin-source-add-actions").Style(style.Width(style.Fill), style.Wrap(true), style.Justify(style.End), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
		buttonWithIcon(tr("Choose directory"), "folder", designsystem.ButtonSecondary).
			Disabled(func() bool { return remote || busy() }).OnClick(a.choosePluginMarketplaceDirectory)
		addingLabel := tr("Adding marketplace…")
		addLabel := tr("Add plugin marketplace")
		label := func() string {
			if busy() {
				return addingLabel
			}
			return addLabel
		}
		designsystem.Button("", designsystem.ButtonPrimary).Label(label).
			Disabled(func() bool { return busy() || strings.TrimSpace(source.Get()) == "" }).
			OnClick(a.addPluginMarketplace).Children(func() {
			icon("plus", design.Controls().IconSize)
			ui.Text(label)
		})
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
				current.sourceEpoch != epoch || current.sourcePending != "" ||
				a.state.Runtime != nil && a.state.Runtime.Remote {
				return
			}
			if err != nil {
				current.sourceError = err.Error()
			} else if len(paths) > 0 {
				current.source.Source, current.sourceError = paths[0], ""
			}
			current.refreshSource()
		})
	}()
}
