package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type legionPageState struct {
	squadID, historyID       string
	shownMembers             string
	history                  bool
	pageRevision             *ui.Signal[uint64]
	listScroll, detailScroll *ui.ScrollState
	dialog, busy             *ui.Signal[bool]
	message                  *ui.Signal[string]
	expandedJob              *ui.Signal[string]
	draft                    contracts.EditLegion
}

func (p *legionPageState) refreshPage() {
	if p.pageRevision != nil {
		p.pageRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (a *App) legionPage() {
	p := &a.legionUI
	if p.pageRevision == nil {
		p.pageRevision = ui.NewSignal(uint64(0))
		p.listScroll, p.detailScroll = ui.NewScrollState(), ui.NewScrollState()
		p.dialog, p.busy = ui.NewSignal(false), ui.NewSignal(false)
		p.message = ui.NewSignal("")
		p.expandedJob = ui.NewSignal("")
	}
	ui.Dynamic(func() {
		p.pageRevision.Get()
		a.legionWorkspace()
	})
	a.legionDialog()
}

func (p *legionPageState) selectItem(history bool, id string) {
	if history != p.history {
		p.listScroll.ScrollTo(0, 0)
	}
	p.history = history
	if history {
		p.historyID = id
	} else {
		p.squadID = id
	}
	p.detailScroll.ScrollTo(0, 0)
	p.refreshPage()
}

func (a *App) legionWorkspace() {
	p := &a.legionUI
	data := a.state.Legion
	active := make(map[string]*contracts.LegionOperation)
	var history []*contracts.LegionOperation
	for i := range data.Operations {
		op := &data.Operations[i]
		if op.Active() {
			active[op.SquadID] = op
		} else {
			history = append(history, op)
		}
	}
	root := ui.Column().Key("legion-workspace").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0))
	size := root.Size()
	root.Children(func() {
		ui.Row().Key("legion-header").Style(s.Width(s.Fill), s.Padding(14, 18), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			icon("bot", 18)
			ui.Text(tr("Legion")).Style(s.FontWeight(s.Bold))
			controlModeSegment(tr("Squads"), tr("Squads"), "list", !p.history).Key("legion-squads").
				OnClick(func() { p.selectItem(false, p.squadID) })
			controlModeSegment(tr("History"), tr("History"), "clock-circle", p.history).Key("legion-history").
				OnClick(func() { p.selectItem(true, p.historyID) })
			ui.Spacer().Style(s.Grow(1))
			if len(data.Squads) > 0 || p.history {
				a.legionCreateButton()
			}
		})
		line()
		if p.history && len(history) == 0 || !p.history && len(data.Squads) == 0 {
			ui.Column().Key("legion-empty").Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
				if p.history {
					icon("clock-circle", 26)
					ui.Text(tr("No past operations")).Style(s.TextColor(s.Palette.TextMuted))
					return
				}
				icon("bot", 28)
				ui.Text(tr("No squads")).Style(s.TextColor(s.Palette.TextMuted))
				a.legionCreateButton()
			})
			return
		}
		narrow := func() bool { return size.Get().Width < 740 }
		ui.Box().Key("legion-body").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Stretch),
			s.Dynamic(func() s.Attr {
				if narrow() {
					return s.Direction(s.Vertical)
				}
				return s.Direction(s.Horizontal)
			})).Children(func() {
			list := designsystem.ScrollViewport(p.listScroll).Key("legion-list").Style(s.Gap(8), s.Padding(14), s.MinHeight(0),
				s.Dynamic(func() s.Attr {
					if narrow() {
						return s.Of(s.Width(s.Fill), s.Height(min(168, size.Get().Height/4)))
					}
					return s.Of(s.Width(260), s.Height(s.Fill), s.NoShrink(true))
				}))
			ui.Box().Style(s.Background(s.Palette.Border), s.NoShrink(true), s.Dynamic(func() s.Attr {
				if narrow() {
					return s.Of(s.Width(s.Fill), s.Height(1))
				}
				return s.Of(s.Width(1), s.Height(s.Fill))
			}))
			detail := designsystem.ScrollViewport(p.detailScroll).Key("legion-detail").
				Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Padding(18), s.Gap(16))
			if p.history {
				slices.SortStableFunc(history, func(x, y *contracts.LegionOperation) int {
					return y.FinishedAt.Compare(x.FinishedAt)
				})
				selected := history[0]
				for _, op := range history {
					if op.ID == p.historyID {
						selected = op
					}
				}
				list.Label(tr("History")).Children(func() {
					for _, op := range history {
						a.legionListItem(op.ID, op.Task, op.SquadName, op.Stage, op == selected)
					}
				})
				detail.Children(func() { a.legionOperation(*selected) })
				return
			}
			selected := a.legionSelectedSquad(data.Squads)
			list.Label(tr("Squads")).Children(func() {
				for _, squad := range data.Squads {
					var stage contracts.LegionStage
					if op := active[squad.ID]; op != nil {
						stage = op.Stage
					}
					a.legionListItem(squad.ID, squad.Name, a.legionProject(squad.ProjectID), stage, squad.ID == selected.ID)
				}
			})
			detail.Children(func() { a.legionSquad(selected, active[selected.ID]) })
		})
	})
}

func (a *App) legionSelectedSquad(squads []contracts.LegionSquad) contracts.LegionSquad {
	project := a.promptProjectID(a.sessionID)
	selected := squads[0]
	for _, squad := range squads {
		if squad.ID == a.legionUI.squadID {
			return squad
		}
		if selected.ProjectID != project && squad.ProjectID == project {
			selected = squad
		}
	}
	return selected
}

func (a *App) legionProject(id string) string {
	for _, project := range a.state.Projects {
		if project.ID == id {
			return project.Name
		}
	}
	return tr("No project")
}

func (a *App) legionListItem(id, title, subtitle string, stage contracts.LegionStage, selected bool) {
	p := &a.legionUI
	key := "legion-squad-"
	if p.history {
		key = "legion-history-"
	}
	controlTileButton(selected).Key(key + id).Style(s.Width(s.Fill)).Label(title).Description(subtitle).Role(ui.RoleRadio).Checked(selected).
		OnClick(func() { p.selectItem(p.history, id) }).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text(title).Style(s.Width(s.Fill), s.FontWeight(600), s.SingleLine(true)).TooltipTruncated()
			ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
				if stage != "" {
					a.legionStageIcon(stage)
				}
				ui.Text(subtitle).Style(s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).TooltipTruncated()
			})
		})
	})
}

func (a *App) legionCreateButton() {
	if len(a.state.Projects) == 0 {
		buttonWithIcon(tr("New project"), "plus", designsystem.ButtonPrimary).Key("legion-new-project").OnClick(a.openNewProject)
		return
	}
	buttonWithIcon(tr("New squad"), "plus", designsystem.ButtonPrimary).Key("legion-new").Disabled(a.legionUI.busy.Get).OnClick(func() {
		projectID := a.promptProjectID(a.sessionID)
		if !a.hasProject(projectID) || projectID == "" {
			projectID = a.state.Projects[0].ID
		}
		a.legionUI.edit(contracts.EditLegion{
			Action: contracts.LegionCreateSquad, ProjectID: projectID, Template: contracts.LegionStandard,
		})
	})
}
