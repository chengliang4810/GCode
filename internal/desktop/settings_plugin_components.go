package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

func (a *App) pluginComponentSettings(c *ui.Context, kind, query string) int {
	var found int
	for _, plugin := range a.state.Plugins.Installed {
		if !plugin.Enabled {
			continue
		}
		for _, component := range plugin.ManagedComponents {
			if component.Kind != kind || !matchesResource(query, component.Name, component.Description, plugin.Name) {
				continue
			}
			a.pluginComponentRow(c, plugin, component)
			found++
		}
	}
	return found
}

func (a *App) pluginComponentRow(c *ui.Context, plugin contracts.InstalledPlugin, component contracts.PluginComponent) {
	designsystem.ResourceListRow(c.Key("plugin-component-"+component.ID), a.palette.Border).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			if component.Kind == "agents" {
				controlResourceNameWithTag(c, component.Name, tr(c, "Global"))
			} else {
				ui.Text(c, component.Name).Wrap().FontWeight(500)
			}
			if component.Description != "" {
				ui.Text(c, component.Description).Wrap().TextColor(a.palette.Muted)
			}
			ui.Text(c, tr(c, "From plugin: %s", plugin.Name)).Wrap().TextColor(a.palette.Muted)
			for _, op := range slices.Backward(a.state.Plugins.Operations) {
				if op.Kind == "plugins.component.toggle" && op.TargetID == component.ID {
					if op.Error != "" {
						ui.Text(c, op.Error).Wrap().TextColor(a.palette.Readable(a.palette.Danger))
					}
					break
				}
			}
		})
		enabled := !component.Disabled
		busy := pluginBusy(a.state.Plugins, plugin.ID)
		label := tr(c, "Enable %s from %s", component.Name, plugin.Name)
		a.controlSwitch(c.Key("plugin-component-enabled-"+component.ID), &enabled, label, busy, func(value bool) {
			a.dispatch(contracts.Command{Kind: "plugins.component.toggle", ID: component.ID, Enabled: value})
		})
	})
}
