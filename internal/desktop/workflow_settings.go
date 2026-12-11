package desktop

import (
	"strconv"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// openWorkflowSettings opens the settings sheet of one run. The sheet starts
// from the run's current settings and only sends the fields that changed.
func (a *App) openWorkflowSettings(key, runID string) {
	run, ok := a.workflowRun(runID)
	if !ok {
		return
	}
	state := a.workflowSettingsFor(key)
	if state.visible.Peek() {
		state.visible.Set(false)
		return
	}
	state.modelID, state.hasModel = run.ModelID, true
	state.concurrency, state.hasConc = workflow.NormalizeConcurrency(run.Concurrency), true
	state.concurrencyText, state.errorText = "", ""
	state.visible.Set(true)
}

func (a *App) workflowSettingsFor(key string) *workflowSettingsState {
	if a.workflowUI.settings == nil {
		a.workflowUI.settings = map[string]*workflowSettingsState{}
	}
	state := a.workflowUI.settings[key]
	if state == nil {
		state = &workflowSettingsState{visible: ui.NewSignal(false)}
		a.workflowUI.settings[key] = state
	}
	return state
}

func (a *App) workflowSettingsPopover(anchor ui.Element, run contracts.WorkflowRun, state *workflowSettingsState) {
	a.footerPopover(anchor, state.visible, "Configure run", 380, false, nil, func() {
		if current, ok := a.workflowRun(run.ID); ok {
			run = current
		}
		busy := a.workflowUI.busy[run.ID]
		draftChanged := ui.NewSignal(uint64(0))
		invalidateDraft := func() { draftChanged.Set(draftChanged.Peek() + 1) }
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(tr("Configure run")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(600))
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("close", tr("Close dialog")).Disabled(busy).OnClick(func() { state.visible.Set(false) })
		})
		ui.ScrollView().Key("workflow-settings-content:"+run.ID).Style(s.Width(s.Fill), s.MaxHeight(320), s.Gap(12)).Children(func() {
			ui.Text(tr("Instance model")).Style(s.Width(s.Fill), s.FontWeight(500))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Leave the session model to inherit it.")).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			a.workflowModelChoices("workflow-settings-models:"+run.ID, a.workflowSessionModel(run), &state.modelID, func(string) {
				state.hasModel = true
				invalidateDraft()
			})
			ui.Text(tr("Max concurrency")).Style(s.Width(s.Fill), s.FontWeight(500))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("The limit only has a lower bound of one.")).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			input := designsystem.TextInput(&state.concurrencyText).Placeholder(strconv.Itoa(state.concurrency)).OnChange(invalidateDraft)
			input.Element.Key("workflow-settings-concurrency:" + run.ID).Style(s.Width(s.Fill)).Label(tr("Max concurrency"))
			ui.Dynamic(func() {
				draftChanged.Get()
				if consequence := a.workflowSettingsConsequence(run, state); consequence != "" {
					ui.Text(consequence).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				}
				if state.errorText != "" {
					ui.Text(state.errorText).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).Disabled(busy).OnClick(func() { state.visible.Set(false) })
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Apply")).Disabled(func() bool {
				draftChanged.Get()
				return busy || !a.workflowSettingsChanged(run, state)
			}).OnClick(func() {
				a.applyWorkflowSettings(run, state)
				invalidateDraft()
			})
		})
	})
}

func (a *App) workflowModelChoices(key, sessionModel string, current *string, pick func(string)) {
	sessionLabel := tr("Session model")
	choices := []struct{ value, label string }{
		{value: "", label: sessionLabel},
	}
	for _, model := range a.state.Models {
		modelLabel := a.runtimeModelLabel(model)
		choices = append(choices, struct{ value, label string }{value: model.ID, label: modelLabel})
		if model.ID == sessionModel {
			choices[0].label = sessionLabel + " (" + modelLabel + ")"
		}
	}
	selected := ui.NewSignal(*current)
	label := func() string {
		for _, choice := range choices {
			if choice.value == selected.Get() {
				return choice.label
			}
		}
		return selected.Get()
	}
	selectModel := designsystem.SelectSignal(selected)
	selectModel.Trigger.Key(key).Style(s.Width(s.Fill)).Label(tr("Instance model")).Value(label).OnChange(func() {
		*current = selected.Peek()
		pick(*current)
	}).Children(func() {
		ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		icon("alt-arrow-down", 13)
	})
	selectModel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel).Children(func() {
			ui.ScrollView().Key("models-scroll").Style(s.MaxHeight(240)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, choice := range choices {
					designsystem.SelectItem(selectModel.Item(choice.value)).Label(choice.label).Children(func() {
						ui.Text(choice.label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						ui.Show(func() bool { return selected.Get() == choice.value }, func() { icon("check", 13) })
					})
				}
			})
		})
	})
}

// workflowSettingsConsequence says what this change does to the run. The
// wording follows the change itself: an unchanged sheet says nothing, and a
// live concurrency change never claims it will stop the run.
func (a *App) workflowSettingsConsequence(run contracts.WorkflowRun, state *workflowSettingsState) string {
	if !a.workflowSettingsChanged(run, state) {
		return ""
	}
	modelChanged := state.hasModel
	target := state.modelID
	if target == "" {
		target = a.workflowSessionModel(run)
	}
	if !modelChanged || target == run.ModelID {
		if run.Status == contracts.WorkflowStatusRunning {
			return a.t("This applies to the running run right away; it does not start a new run.")
		}
		return a.t("This starts another run with the new settings; the finished steps are kept.")
	}
	switch run.Status {
	case contracts.WorkflowStatusPending:
		return a.t("This starts another run with the new settings; the current run has not started any step yet.")
	case contracts.WorkflowStatusStopped:
		return a.t("This starts another run with the new settings and keeps the finished steps.")
	case contracts.WorkflowStatusErrored:
		return a.t("This starts another run with the new settings and retries; the finished steps are kept.")
	default:
		return a.t("This stops the current run and starts another one with the new settings; the finished steps are kept.")
	}
}

// workflowSessionModel is the model the run's session uses.
func (a *App) workflowSessionModel(run contracts.WorkflowRun) string {
	return a.workflowSessionModelByID(run.SessionID)
}

// workflowSessionModelByID is the model a session uses.
func (a *App) workflowSessionModelByID(sessionID string) string {
	for _, session := range a.state.Sessions {
		if session.ID == sessionID {
			return session.ModelID
		}
	}
	return ""
}

// workflowSettingsChanged reports whether the sheet differs from the run's
// current settings. An unchanged sheet cannot be applied.
func (a *App) workflowSettingsChanged(run contracts.WorkflowRun, state *workflowSettingsState) bool {
	if state.hasModel {
		target := state.modelID
		if target == "" {
			target = a.workflowSessionModel(run)
		}
		if target != run.ModelID {
			return true
		}
	}
	if state.hasConc {
		value := state.concurrency
		if state.concurrencyText != "" {
			parsed, err := strconv.Atoi(state.concurrencyText)
			if err != nil {
				return false
			}
			value = parsed
		}
		if workflow.NormalizeConcurrency(value) != workflow.NormalizeConcurrency(run.Concurrency) {
			return true
		}
	}
	return false
}

// applyWorkflowSettings sends the changed fields of one run's settings.
func (a *App) applyWorkflowSettings(run contracts.WorkflowRun, state *workflowSettingsState) {
	change := contracts.WorkflowSettingsChange{RunID: run.ID}
	if state.hasModel {
		target := state.modelID
		if target == "" {
			target = a.workflowSessionModel(run)
		}
		if target != run.ModelID {
			change.ModelID, change.HasModel = target, true
		}
	}
	if state.hasConc {
		value := state.concurrency
		if state.concurrencyText != "" {
			parsed, err := strconv.Atoi(state.concurrencyText)
			if err != nil {
				state.errorText = a.t("The concurrency must be a whole number.")
				return
			}
			value = parsed
		}
		if workflow.NormalizeConcurrency(value) != workflow.NormalizeConcurrency(run.Concurrency) {
			change.Concurrency, change.HasConc = value, true
		}
	}
	if !change.HasModel && !change.HasConc {
		state.errorText = a.t("This is the run's current settings.")
		return
	}
	a.markWorkflowBusy(run.ID)
	state.visible.Set(false)
	a.dispatch(contracts.Command{Kind: "workflow.retune", Workflow: &contracts.WorkflowCommand{Settings: &change}})
}
