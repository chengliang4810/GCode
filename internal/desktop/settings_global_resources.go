package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

type globalResourceLabels struct {
	itemKey, groupKey           string
	heading, load, enable, none string
}

var globalSkillLabels = globalResourceLabels{
	itemKey: "global-skill", groupKey: "global-skills",
	heading: "Global skills",
	load:    "Load global skills",
	enable:  "Enable global skill %s",
	none:    "No global skills found in ~/.agents/skills",
}

var globalAgentLabels = globalResourceLabels{
	itemKey: "global-agent", groupKey: "global-agents",
	heading: "Global subagents",
	load:    "Load global subagents",
	enable:  "Enable global subagent %s",
	none:    "No global subagents found",
}

func (a *App) globalResourceSettings(c *ui.Context, query string, global contracts.GlobalResourceState, labels globalResourceLabels) int {
	matches := func(item contracts.GlobalResource) bool {
		return matchesResource(query, item.Name, item.Description, item.Path)
	}
	if query != "" && !slices.ContainsFunc(global.Items, matches) {
		return 0
	}
	ui.Text(c.Key(labels.groupKey+"-heading"), tr(c, labels.heading)).FontWeight(500).Role(ui.RoleHeading)
	designsystem.ResourceListRow(c.Key(labels.groupKey+"-toggle"), a.palette.Border).Children(func() {
		label := tr(c, labels.load)
		ui.Text(c, label).Grow(1).MinWidth(0).Wrap()
		enabled := !global.Disabled
		a.controlSwitch(c.Key(labels.groupKey+"-enabled"), &enabled, label, false, func(enabled bool) {
			a.dispatch(contracts.Command{Kind: "resource." + labels.groupKey + ".toggle", Enabled: enabled})
		})
	})
	var found int
	for _, item := range global.Items {
		if !matches(item) {
			continue
		}
		found++
		designsystem.ResourceListRow(c.Key(labels.itemKey+"-"+item.ID), a.palette.Border).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, item.Name).Wrap().FontWeight(500)
				if item.Description != "" {
					ui.Text(c, item.Description).Wrap().TextColor(a.palette.Muted)
				}
				location := ui.Text(c, item.Path).FillWidth().SingleLine().Ellipsis("…").TextColor(a.palette.Muted)
				ui.TooltipWhenTruncated(location, location, item.Path)
			})
			enabled := !global.Disabled && !item.Disabled
			label := tr(c, labels.enable, item.Name)
			a.controlSwitch(c.Key(labels.itemKey+"-enabled-"+item.ID), &enabled, label, global.Disabled, func(enabled bool) {
				a.dispatch(contracts.Command{Kind: "resource." + labels.itemKey + ".toggle", ID: item.ID, Enabled: enabled})
			})
		})
	}
	if found == 0 {
		ui.Text(c, tr(c, labels.none)).TextColor(a.palette.Muted).Wrap()
	}
	return found
}
