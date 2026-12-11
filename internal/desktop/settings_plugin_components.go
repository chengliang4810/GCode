package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) pluginComponentSettings(kind, query string) int {
	a.transcriptUpdates().Get()
	var found int
	for _, plugin := range a.state.Plugins.Installed {
		if !plugin.Enabled {
			continue
		}
		for _, component := range plugin.ManagedComponents {
			if component.Kind != kind || !matchesResource(query, component.Name, component.Description, plugin.Name) {
				continue
			}
			a.pluginComponentRow(plugin, component)
			found++
		}
	}
	return found
}

func (a *App) pluginComponentRow(plugin contracts.InstalledPlugin, component contracts.PluginComponent) {
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	designsystem.ResourceListRow(a.palette.Border).Key("plugin-component-" + component.ID).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			if component.Kind == "agents" {
				controlResourceNameWithTag(component.Name, tr("Global"))
			} else {
				ui.Text(component.Name).Style(s.FontWeight(500))
			}
			if component.Description != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(component.Description).Style(s.TextColor(a.palette.Muted))
			}
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("From plugin: %s", plugin.Name)).Style(s.TextColor(a.palette.Muted))
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, op := range slices.Backward(a.state.Plugins.Operations) {
				if op.Kind == "plugins.component.toggle" && op.TargetID == component.ID {
					if op.Error != "" {
						// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(op.Error).Style(s.TextColor(a.palette.Readable(a.palette.Danger)))
					}
					break
				}
			}
		})
		enabled := !component.Disabled
		busy := pluginBusy(a.state.Plugins, plugin.ID)
		label := tr("Enable %s from %s", component.Name, plugin.Name)
		// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
		a.controlSwitch(&enabled, label, busy, func(value bool) {
			a.dispatch(contracts.Command{Kind: "plugins.component.toggle", ID: component.ID, Enabled: value})
		})
	})
}
