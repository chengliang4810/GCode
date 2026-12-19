package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type globalResourceLabels struct {
	itemKey, groupKey       string
	itemAction, groupAction contracts.EditResourceAction
	load, enable            string
}

var globalAgentLabels = globalResourceLabels{
	itemAction: contracts.ToggleGlobalAgent, groupAction: contracts.ToggleGlobalAgents,
	itemKey: "global-agent", groupKey: "global-agents",
	load:   "Load global subagents",
	enable: "Enable global subagent %s",
}

func (a *App) globalResourceLoadSwitch(global contracts.GlobalResourceState, labels globalResourceLabels) {
	enabled := !global.Disabled
	a.controlSwitch(&enabled, tr(labels.load), false, func(enabled bool) {
		a.dispatch(contracts.EditResource{Action: labels.groupAction, Enabled: enabled})
	}).Key(labels.groupKey + "-enabled")
}

func (a *App) globalResourceSettings(query string, global contracts.GlobalResourceState, labels globalResourceLabels) int {
	matches := func(item contracts.GlobalResource) bool {
		return matchesResource(query, item.Name, item.Description, item.Path)
	}
	if query != "" && !slices.ContainsFunc(global.Items, matches) {
		return 0
	}
	var found int
	for _, item := range global.Items {
		if !matches(item) {
			continue
		}
		found++
		fileAgent := a.globalFileSubagent(item.Path)
		designsystem.ResourceListRow(a.palette.Border).Key(labels.itemKey + "-" + item.ID).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				controlResourceNameWithTag(item.Name, tr("Global"))
				if item.Description != "" {
					ui.Text(item.Description).Style(s.TextColor(a.palette.Muted))
				}
				location := ui.Text(item.Path).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(a.palette.Muted))
				location.TooltipTruncated()
				if fileAgent != nil {
					a.fileSubagentModelSummary(*fileAgent)
				}
			})
			if fileAgent != nil {
				a.fileSubagentModelButton(*fileAgent)
			}
			enabled := !global.Disabled && !item.Disabled
			label := tr(labels.enable, item.Name)
			a.controlSwitch(&enabled, label, global.Disabled, func(enabled bool) {
				a.dispatch(contracts.EditResource{Action: labels.itemAction, ID: item.ID, Enabled: enabled})
			}).Key(labels.itemKey + "-enabled-" + item.ID)
		})
	}
	return found
}
