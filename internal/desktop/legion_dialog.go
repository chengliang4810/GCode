package desktop

import (
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (p *legionPageState) edit(command contracts.EditLegion) {
	if p.busy.Peek() {
		return
	}
	p.draft = command.Clone()
	if command.Action == contracts.LegionCreateSquad {
		p.draft.Members = legionTemplateMembers(command.Template, nil)
	}
	p.message.Set("")
	p.dialog.Set(true)
}

func (a *App) legionDialog() {
	p := &a.legionUI
	ui.Watch(p.dialog.Get, func(open, wasOpen bool) {
		if !open && wasOpen && p.busy.Peek() {
			p.dialog.Set(true)
		}
	})
	title := func() string {
		switch p.draft.Action {
		case contracts.LegionCreateSquad:
			return tr("New squad")
		case contracts.LegionUpdateSquad:
			return tr("Edit squad")
		case contracts.LegionDeleteSquad:
			return tr("Delete squad")
		case contracts.LegionDeploy:
			return tr("Deploy squad")
		case contracts.LegionRework:
			return tr("Request rework")
		case contracts.LegionStop:
			return tr("Stop operation")
		}
		return ""
	}
	a.drawSettingsDialogContent("legion-dialog", title, p.dialog, 720, p.busy.Get, p.message.Get, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Disabled(p.busy.Get).Children(func() {
			d := &p.draft
			switch d.Action {
			case contracts.LegionCreateSquad, contracts.LegionUpdateSquad:
				a.legionSquadForm()
			case contracts.LegionDeleteSquad:
				ui.Text(tr("Delete squad “%s”? Past operations will be kept.", d.Name)).Style(s.Width(s.Fill))
			case contracts.LegionDeploy:
				ui.Text(d.Name + " (" + a.legionProject(d.ProjectID) + ")").Style(s.Width(s.Fill))
				legionTextArea("legion-task", "Operation task", &d.Task, 152)
			case contracts.LegionRework:
				a.legionReworkForm()
			case contracts.LegionStop:
				ui.Text(tr("Stop the operation and its running tasks?")).Style(s.Width(s.Fill))
			}
		})
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Wrap(true), s.Gap(8)).Disabled(p.busy.Get).Children(func() {
			textButton(tr("Cancel")).Key("legion-cancel").OnClick(func() { p.dialog.Set(false) })
			var submit ui.Element
			switch p.draft.Action {
			case contracts.LegionDeleteSquad:
				designsystem.HoldDelete(tr("Confirm delete"), p.busy.Get, a.submitLegionForm).Key("legion-submit")
				return
			case contracts.LegionStop:
				submit = dangerButton(tr("Confirm stop"))
			case contracts.LegionDeploy:
				submit = primaryButton(tr("Deploy"))
			case contracts.LegionRework:
				submit = primaryButton(tr("Send feedback"))
			default:
				submit = primaryButton(tr("Save"))
			}
			submit.Key("legion-submit").OnClick(a.submitLegionForm)
		})
	})
}

func legionTextArea(key, label string, value *string, height float32) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text(tr(label)).Style(s.TextColor(s.Palette.TextMuted))
		designsystem.TextArea(value).Element.Key(key).Label(tr(label)).Style(s.Width(s.Fill), s.Height(height))
	})
}

func (a *App) submitLegionForm() {
	p := &a.legionUI
	d := p.draft.Clone()
	switch d.Action {
	case contracts.LegionCreateSquad, contracts.LegionUpdateSquad:
		if strings.TrimSpace(d.Name) == "" {
			p.message.Set(tr("Enter a squad name."))
			return
		}
		for _, member := range d.Members {
			if strings.TrimSpace(member.Name) == "" {
				p.message.Set(tr("Enter a name for every member."))
				return
			}
		}
	case contracts.LegionDeploy:
		d.Name = ""
		if strings.TrimSpace(d.Task) == "" {
			p.message.Set(tr("Describe the task for the squad."))
			return
		}
	case contracts.LegionRework:
		if strings.TrimSpace(d.Feedback) == "" {
			p.message.Set(tr("Describe what needs to change."))
			return
		}
	case contracts.LegionDeleteSquad:
		d.Name = ""
	}
	a.legionAction(d)
}

func (a *App) legionAction(command contracts.EditLegion) {
	p := &a.legionUI
	if p.busy.Peek() {
		return
	}
	p.busy.Set(true)
	p.message.Set("")
	previous := a.state.Legion.Squads
	scope, generation := a.captureSessionScope()
	operation := command.Freeze()
	ctx, service := a.ctx, a.service
	a.backgroundTask(func() func() {
		err := operation.Apply(ctx, service)
		snapshot, snapshotErr := service.Snapshot(ctx, scope...)
		return func() {
			p.busy.Set(false)
			if snapshotErr == nil && a.sessionGenerationCurrent(generation, scope) {
				a.apply(snapshot)
			}
			if err != nil {
				if p.dialog.Peek() {
					p.message.Set(a.t(a.serviceError(err)))
				} else {
					a.notification(toastError, a.serviceError(err))
				}
				return
			}
			p.dialog.Set(false)
			if snapshotErr != nil {
				a.notification(toastWarning, a.t("Legion updated, but the page could not be refreshed."))
				return
			}
			switch command.Action {
			case contracts.LegionCreateSquad:
				for _, squad := range slices.Backward(snapshot.Legion.Squads) {
					if squad.ProjectID != command.ProjectID || squad.Name != strings.TrimSpace(command.Name) {
						continue
					}
					if !slices.ContainsFunc(previous, func(old contracts.LegionSquad) bool {
						return old.ID == squad.ID
					}) {
						p.selectItem(false, squad.ID)
						break
					}
				}
			case contracts.LegionDeleteSquad:
				p.selectItem(false, "")
			case contracts.LegionAccept:
				p.selectItem(true, command.OperationID)
			case contracts.LegionDeploy:
				p.selectItem(false, command.SquadID)
			}
		}
	})
}
