package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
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
	load:   "Load global subagents",
	enable: "Enable global subagent %s",
}

func (a *App) globalResourceLoadSwitch(global contracts.GlobalResourceState, labels globalResourceLabels) {
	enabled := !global.Disabled
	// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
	a.controlSwitch(&enabled, tr(labels.load), false, func(enabled bool) {
		a.dispatch(contracts.Command{Kind: "resource." + labels.groupKey + ".toggle", Enabled: enabled})
	})
}

func (a *App) globalResourceSettings(query string, global contracts.GlobalResourceState, labels globalResourceLabels) int {
	c := ui.Current()
	matches := func(item contracts.GlobalResource) bool {
		return matchesResource(query, item.Name, item.Description, item.Path)
	}
	if query != "" && !slices.ContainsFunc(global.Items, matches) {
		return 0
	}
	isAgent := labels.groupKey == globalAgentLabels.groupKey
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !isAgent {
		ui.Text(tr(labels.heading)).Key(labels.groupKey + "-heading").Style(s.FontWeight(500)).Role(ui.RoleHeading)
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.ResourceListRow(c.Key(labels.groupKey+"-toggle"), a.palette.Border).Children(func() {
			ui.Text(tr(labels.load)).Style(s.Grow(1), s.MinWidth(0))
			a.globalResourceLoadSwitch(global, labels)
		})
	}
	var found int
	for _, item := range global.Items {
		if !matches(item) {
			continue
		}
		found++
		var fileAgent *contracts.SubagentProfile
		if isAgent {
			fileAgent = a.globalFileSubagent(item.Path)
		}
		designsystem.ResourceListRow(c.Key(labels.itemKey+"-"+item.ID), a.palette.Border).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if isAgent {
					controlResourceNameWithTag(item.Name, tr("Global"))
				} else {
					ui.Text(item.Name).Style(s.FontWeight(500))
				}
				if item.Description != "" {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(item.Description).Style(s.TextColor(a.palette.Muted))
				}
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				location := ui.Text(item.Path).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(a.palette.Muted))
				// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
				ui.TooltipWhenTruncated(location, location, item.Path)
				if fileAgent != nil {
					a.fileSubagentModelSummary(*fileAgent)
				}
			})
			if fileAgent != nil {
				a.fileSubagentModelButton(*fileAgent)
			}
			enabled := !global.Disabled && !item.Disabled
			label := tr(labels.enable, item.Name)
			// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
			a.controlSwitch(&enabled, label, global.Disabled, func(enabled bool) {
				a.dispatch(contracts.Command{Kind: "resource." + labels.itemKey + ".toggle", ID: item.ID, Enabled: enabled})
			})
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if found == 0 && !isAgent {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(labels.none)).Style(s.TextColor(a.palette.Muted))
	}
	return found
}
