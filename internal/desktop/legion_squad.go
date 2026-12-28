package desktop

import (
	"fmt"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func legionRole(role contracts.LegionRole) string {
	switch role {
	case contracts.LegionCommander:
		return tr("Commander")
	case contracts.LegionScout:
		return tr("Scout")
	case contracts.LegionEngineer:
		return tr("Engineer")
	case contracts.LegionReviewer:
		return tr("Reviewer")
	}
	return string(role)
}

func legionTemplateName(template contracts.LegionTemplate) string {
	switch template {
	case contracts.LegionLight:
		return tr("Light squad")
	case contracts.LegionAssault:
		return tr("Assault squad")
	default:
		return tr("Standard squad")
	}
}

func legionTemplateMembers(template contracts.LegionTemplate, previous []contracts.LegionMember) []contracts.LegionMember {
	members := contracts.DefaultLegionMembers(template)
	byRole := make(map[contracts.LegionRole][]contracts.LegionMember)
	for _, member := range previous {
		byRole[member.Role] = append(byRole[member.Role], member)
	}
	for i := range members {
		role := members[i].Role
		if prior := byRole[role]; len(prior) > 0 {
			members[i], byRole[role] = prior[0], prior[1:]
		} else if role != contracts.LegionEngineer {
			members[i].Name = legionRole(role)
		}
		if template == contracts.LegionAssault && role == contracts.LegionEngineer {
			members[i].Area = ""
		}
	}
	return members
}

func (a *App) legionSquad(squad contracts.LegionSquad, active *contracts.LegionOperation) {
	p := &a.legionUI
	ui.Column().Key("legion-details-"+squad.ID).Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(squad.Name).Style(s.Grow(1), s.MinWidth(0), s.FontWeight(s.Bold))
			controlSquadMembers(squad.Members, p.shownMembers != squad.ID)
			p.shownMembers = squad.ID
		})
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(a.legionProject(squad.ProjectID)).Style(s.MinWidth(0), s.TextColor(s.Palette.TextMuted))
			controlResourceBadge(legionTemplateName(squad.Template))
		})
	})
	if active != nil {
		a.legionOperation(*active)
		return
	}
	cmd := contracts.EditLegion{ProjectID: squad.ProjectID, SquadID: squad.ID, Name: squad.Name}
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Disabled(p.busy.Get).Children(func() {
		occupied := slices.ContainsFunc(a.state.Legion.Operations, func(op contracts.LegionOperation) bool {
			return op.ProjectID == squad.ProjectID && op.Active()
		})
		deploy := buttonWithIcon(tr("Deploy"), "action-play", designsystem.ButtonPrimary).Key("legion-deploy").
			Disabled(occupied || !a.hasProject(squad.ProjectID)).OnClick(func() {
			d := cmd
			d.Action = contracts.LegionDeploy
			p.edit(d)
		})
		if occupied {
			deploy.Tooltip(tr("This project already has an active operation."))
		}
		textButton(tr("Edit squad")).Key("legion-edit").OnClick(func() {
			d := cmd
			d.Action, d.Template, d.Members = contracts.LegionUpdateSquad, squad.Template, squad.Members
			d.Orders, d.Objectives = squad.Orders, squad.Objectives
			p.edit(d)
		})
		iconButton("trash-bin-minimalistic", tr("Delete squad")).Key("legion-delete").OnClick(func() {
			d := cmd
			d.Action = contracts.LegionDeleteSquad
			p.edit(d)
		})
	})
	legionRecord(squad.Stats)
	a.legionRoster(squad.Members)
	legionSection("Standing orders", squad.Orders)
	legionSection("Acceptance criteria", squad.Objectives)
}

func legionRecord(stats contracts.LegionStats) {
	if stats.Operations > 0 {
		ui.Text(tr("%d operations, %d wins, %d reworks, %d stopped",
			stats.Operations, stats.Wins, stats.Reworks, stats.Stopped)).
			Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))
	}
}

func (a *App) legionRoster(members []contracts.LegionMember) {
	if len(members) == 0 {
		return
	}
	automationSection("Squad members", func() {
		a.settingsCard(func() {
			for i, m := range members {
				if i > 0 {
					line()
				}
				ui.Column().Key("legion-member-"+m.ID).Style(s.Width(s.Fill), s.Gap(5), s.Padding(12)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(m.Name).Style(s.MinWidth(0), s.FontWeight(600))
						if role := legionRole(m.Role); role != m.Name {
							controlResourceBadge(role)
						}
					})
					model := m.ModelID
					if model == "" {
						model = tr("Default")
					}
					if m.Reasoning != "" {
						model += " (" + tr(m.Reasoning) + ")"
					}
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10), s.Align(s.Center)).Children(func() {
						automationSummaryTexts(m.Agent, model)
					})
					if m.Area != "" {
						ui.Text(m.Area).Style(s.Width(s.Fill)).Selectable()
					}
					if m.Instructions != "" {
						ui.Text(m.Instructions).Style(s.Width(s.Fill)).Selectable()
					}
					legionRecord(m.Stats)
				})
			}
		})
	})
}

func (a *App) legionSquadForm() {
	p := &a.legionUI
	d := &p.draft
	project := ui.NewSignal(d.ProjectID)
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
		automationField(220, func() { resourceText("legion-name", "Squad name", &d.Name) })
		automationField(200, func() {
			ui.Text(tr("Project")).Style(s.TextColor(s.Palette.TextMuted))
			if d.Action == contracts.LegionUpdateSquad {
				ui.Text(a.legionProject(d.ProjectID)).Style(s.Width(s.Fill))
				return
			}
			var options []settingOption
			for _, item := range a.state.Projects {
				options = append(options, settingOption{item.ID, item.Name + " (" + item.Path + ")"})
			}
			worktreeChoice("legion-project", "Project", project, options, p.busy.Get)
			ui.Watch(project.Get, func(id, _ string) { d.ProjectID = id })
		})
	})
	template := ui.NewSignal(d.Template)
	rosters := make(map[contracts.LegionTemplate][]contracts.LegionMember)
	ui.Dynamic(func() {
		current := template.Get()
		ui.Row().Key("legion-templates").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
			for _, item := range []contracts.LegionTemplate{contracts.LegionLight, contracts.LegionStandard, contracts.LegionAssault} {
				name := legionTemplateName(item)
				controlModeSegment(name, name, "bot", current == item).Key("legion-template-" + string(item)).OnClick(func() {
					if item == current {
						return
					}
					rosters[current] = d.Members
					d.Members = rosters[item]
					if d.Members == nil {
						d.Members = legionTemplateMembers(item, rosters[current])
					}
					d.Template = item
					template.Set(item)
				})
			}
		})
		var description string
		switch current {
		case contracts.LegionLight:
			description = tr("One engineer implements the plan before review.")
		case contracts.LegionStandard:
			description = tr("Engineers work in parallel on separate paths.")
		case contracts.LegionAssault:
			description = tr("Engineers try the same task in separate worktrees. The reviewer picks one result.")
		}
		ui.Text(description).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
		a.legionMemberEditor(project)
	})
	legionTextArea("legion-orders", "Standing orders", &d.Orders, 76)
	legionTextArea("legion-objectives", "Acceptance criteria", &d.Objectives, 76)
}

func (a *App) legionMemberEditor(project *ui.Signal[string]) {
	d := &a.legionUI.draft
	selected := ui.NewSignal(-1)
	revision := ui.NewSignal(0)
	ui.Dynamic(func() {
		revision.Get()
		count := make(map[contracts.LegionRole]int)
		for _, member := range d.Members {
			count[member.Role]++
		}
		minEngineers := 1
		if d.Template == contracts.LegionAssault {
			minEngineers = 2
		}
		a.settingsCard(func() {
			for i := range d.Members {
				member := &d.Members[i]
				name := ui.NewSignal(member.Name)
				key := fmt.Sprintf("legion-roster-%d", i)
				if i > 0 {
					line()
				}
				ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Align(s.Center), s.Gap(8)).Children(func() {
					role := legionRole(member.Role)
					expanded := func() bool { return selected.Get() == i }
					designsystem.RowButton().Key(key).Label(func() string { return tr("Configure %s", name.Get()) }).
						Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
						if selected.Peek() == i {
							selected.Set(-1)
						} else {
							selected.Set(i)
						}
					}).Children(func() {
						ui.DynamicOn(expanded, func(open bool) {
							if open {
								icon("alt-arrow-down", 14)
							} else {
								icon("alt-arrow-right", 14)
							}
						})
						ui.Text(name.Get).Style(s.MinWidth(0), s.Grow(1), s.SingleLine(true)).TooltipTruncated()
						ui.Show(func() bool { return name.Get() != role }, func() { controlResourceBadge(role) })
					})
					if member.Role == contracts.LegionScout || member.Role == contracts.LegionEngineer && count[member.Role] > minEngineers {
						iconButton("close", tr("Remove member")).Key(key + "-remove").OnClick(func() {
							d.Members = slices.Delete(d.Members, i, i+1)
							selected.Set(-1)
							revision.Set(revision.Peek() + 1)
						})
					}
				})
				ui.Show(func() bool { return selected.Get() == i }, func() {
					a.legionMemberFields(member, name, project)
				})
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
			add := func(role contracts.LegionRole, agent string) {
				d.Members = append(d.Members, contracts.LegionMember{
					Role: role, Agent: agent, Name: fmt.Sprintf("%s %d", legionRole(role), count[role]+1),
				})
				revision.Set(revision.Peek() + 1)
				selected.Set(len(d.Members) - 1)
			}
			if d.Template != contracts.LegionLight && count[contracts.LegionEngineer] < 8 {
				textButton(tr("Add engineer")).Key("legion-add-engineer").OnClick(func() { add(contracts.LegionEngineer, "general-purpose") })
			}
			if count[contracts.LegionScout] < 8 {
				textButton(tr("Add scout")).Key("legion-add-scout").OnClick(func() { add(contracts.LegionScout, "Explore") })
			}
		})
	})
}

func (a *App) legionMemberFields(m *contracts.LegionMember, name, project *ui.Signal[string]) {
	ui.Column().Key("legion-member-fields").Style(s.Width(s.Fill), s.Padding(8, 12, 12, 12), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10)).Children(func() {
			automationField(170, func() {
				ui.Text(tr("Member name")).Style(s.TextColor(s.Palette.TextMuted))
				input := designsystem.TextInputSignal(name).OnChange(func() { m.Name = name.Peek() })
				input.Element.Key("legion-member-name").Label(tr("Member name")).Style(s.Width(s.Fill))
			})
			automationField(180, func() {
				var options []settingOption
				for _, profile := range contracts.EffectiveSubagentProfiles(a.state.Settings.Subagents) {
					if profile.Disabled || m.Role == contracts.LegionEngineer && contracts.IsReadOnlySubagent(profile.ID) {
						continue
					}
					label := profile.Name
					if contracts.IsBuiltinSubagent(profile.ID) {
						label = tr(label)
					}
					options = append(options, settingOption{profile.ID, label})
				}
				agent := a.legionChoice("legion-agent", "Agent", m.Agent, options)
				ui.Watch(agent.Get, func(current, _ string) { m.Agent = current })
			})
			if m.Role != contracts.LegionEngineer || a.legionUI.draft.Template != contracts.LegionAssault {
				automationField(170, func() { resourceText("legion-area", "Project-relative path", &m.Area) })
			}
		})
		ui.DynamicOn(project.Get, func(id string) {
			choices := a.state.ChoicesFor(id)
			options := []settingOption{{"", tr("Default")}}
			for _, model := range choices.Models {
				if !slices.ContainsFunc(choices.Providers, func(p contracts.Provider) bool {
					return p.ID == model.ProviderID && p.Enabled
				}) {
					continue
				}
				options = append(options, settingOption{model.ID, modelProviderLabel(choices.Providers, model)})
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10)).Children(func() {
				var model *ui.Signal[string]
				automationField(210, func() { model = a.legionChoice("legion-model", "Model", m.ModelID, options) })
				ui.Watch(model.Get, func(current, _ string) {
					if current != m.ModelID {
						m.ModelID, m.Reasoning = current, ""
					}
				})
				ui.DynamicOn(model.Get, func(id string) {
					levels := contracts.ModelByID(choices.Models, id).ReasoningLevels
					if len(levels) == 0 && m.Reasoning == "" {
						return
					}
					levelsWithDefault := []settingOption{{"", "Default"}}
					for _, level := range levels {
						if value, err := contracts.NormalizeSubagentEffort(level); err == nil && value != "" {
							levelsWithDefault = append(levelsWithDefault, settingOption{value, level})
						}
					}
					automationField(160, func() { a.automationSelect("legion-effort", "Reasoning effort", &m.Reasoning, levelsWithDefault) })
				})
			})
		})
		legionTextArea("legion-instructions", "Member instructions", &m.Instructions, 72)
	})
}

func (a *App) legionChoice(key, label, value string, choices []settingOption) *ui.Signal[string] {
	ui.Text(tr(label)).Style(s.TextColor(s.Palette.TextMuted))
	selected := ui.NewSignal(value)
	worktreeChoice(key, label, selected, choices, a.legionUI.busy.Get)
	return selected
}
